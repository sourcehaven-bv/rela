package entitymanager

import (
	"context"
	"errors"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// UpdateEntity replaces a whole entity and runs validation, automation and
// cascade processing. Use [Manager.PatchEntity] for partial or redacted input.
// Structural validation precedes the existence check. The stored row at the
// written face supplies the authorization subject and the previous values.
func (m *Manager) UpdateEntity(ctx context.Context, e *entity.Entity) (*entity.UpdateResult, error) {
	ctx = withStoreAttribution(ctx)
	if e == nil {
		return nil, errors.New("entitymanager: UpdateEntity: entity is nil")
	}
	hooked := m.deps.TxHooks.Save != nil && !m.cascadeWrite && m.deps.TxHooks.Save.Has(e.Type)
	preErrs := withoutRowsShape(metamodel.NewValidator(m.deps.Meta).ValidateEntity(e.ID, e.Type, e.Properties))
	if hard := structuralErrors(preErrs); len(hard) > 0 && !hooked {
		return nil, newValidationError(hard)
	}

	oldEntity, getErr := m.deps.Store.GetEntity(ctx, entity.Ref{ID: e.ID, Face: e.Face})
	if getErr != nil {
		if !errors.Is(getErr, store.ErrNotFound) {
			return nil, getErr
		}
		return nil, fmt.Errorf("%w: %s", ErrEntityNotFound, e.ID)
	}
	if rErr := requireReadableRow(ctx, faceGateOf(m), e.ID, []*entity.Entity{oldEntity}); rErr != nil {
		return nil, rErr
	}
	if err := m.authorizeAndAudit(ctx, entityUpdateRequest(e.Type, e.Ref())); err != nil {
		return nil, err
	}
	if err := rejectComputedChanges(m.deps, oldEntity, e); err != nil {
		return nil, err
	}
	if err := rejectFileChanges(m.deps.Meta, oldEntity, e); err != nil {
		return nil, err
	}
	if err := rejectExternalRefChanges(m.deps.Meta, oldEntity, e, false); err != nil {
		return nil, err
	}
	if hooked || len(metamodel.FileProperties(m.deps.Meta, e.Type)) > 0 {
		return updateKeepingFileValues(ctx, m, e, oldEntity)
	}

	return m.updateCore(ctx, e, oldEntity, "", nil, false)
}

// updateKeepingFileValues is the write half of [Manager.UpdateEntity] for a
// type with file properties. The caller's file values have passed the
// file-property rule against old; they are replaced by the stored values
// (see [pinStoredFileValues]) and the write is conditional on old's version.
// A stamp that lands between the read and the write is therefore retried
// against the new row rather than reverted, which would leave the face
// naming bytes the attachment service has already deleted. The rest of the
// save stays last-writer-wins: each retry writes the caller's other values
// again.
func updateKeepingFileValues(
	ctx context.Context, m *Manager, e, old *entity.Entity,
) (*entity.UpdateResult, error) {
	first := true
	orig := e.Clone()
	return patchWithRetry(ctx, true, func(bool) (*entity.UpdateResult, error) {
		if !first {
			*e = *orig.Clone()
			fresh, err := m.deps.Store.GetEntity(ctx, entity.Ref{ID: e.ID, Face: e.Face})
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return nil, fmt.Errorf("%w: %s", ErrEntityNotFound, e.ID)
				}
				return nil, err
			}
			if err := rejectComputedChanges(m.deps, fresh, e); err != nil {
				return nil, err
			}
			old = fresh
		}
		first = false
		pinStoredFileValues(m.deps.Meta, old, e, "")
		return m.updateCore(ctx, e, old, string(store.VersionOf(old)), nil, true)
	})
}

// PatchEntity merges named changes into the raw stored row. It preserves
// unnamed properties, including those hidden from the caller. A row outside
// the read gate returns [ErrEntityNotFound]. Field-gated handles check the
// caller's changes before applying automation.
// With ExpectedVersion the store checks the caller's version atomically and
// returns a [store.VersionConflictError] on mismatch. Otherwise each attempt
// compares against its merge base and retries boundedly on conflict, repeating
// the read, authorization and merge. The cascade runs after persistence.
func (m *Manager) PatchEntity(
	ctx context.Context, id string, p entity.Patch,
) (*entity.UpdateResult, error) {
	return patchEntity(ctx, m, id, p, patchPre{})
}

// patchEntity is [Manager.PatchEntity] with the extra checks in pre. A grant
// that covers the stored row stands in for the attempt's authorization; see
// [UpdateGrant]. pre.check runs on every attempt; see [ScopedUpdates].
func patchEntity(
	ctx context.Context, m *Manager, id string, p entity.Patch, pre patchPre,
) (*entity.UpdateResult, error) {
	ctx = withStoreAttribution(ctx)
	if id == "" {
		return nil, errors.New("entitymanager: PatchEntity: id is empty")
	}
	if expect, view, ok := claimExpectation(ctx); ok {
		own := pre.check
		return m.patchEntityOnce(ctx, id, p, true, "", patchPre{
			grant: pre.grant,
			check: func(stored *entity.Entity) error {
				if own != nil {
					if err := own(stored); err != nil {
						return err
					}
				}
				return checkCallerToken(ctx, stored.Ref(), expect, view)
			},
		})
	}
	return patchWithRetry(ctx, p.ExpectedVersion == "", func(pinToRead bool) (*entity.UpdateResult, error) {
		return m.patchEntityOnce(ctx, id, p, pinToRead, "", pre)
	})
}

// AuthorizeUpdate checks readability and update permission before the caller
// spends work preparing a patch. An unreadable row returns [ErrEntityNotFound].
// A denied update records one denied-write audit entry.
// Use the returned [UpdateGrant] to apply the patch with this authorization.
// A direct call to [Manager.PatchEntity] checks authorization again.
func (m *Manager) AuthorizeUpdate(ctx context.Context, row *entity.Entity) (UpdateGrant, error) {
	if row == nil {
		return UpdateGrant{}, errors.New("entitymanager: AuthorizeUpdate: nil row")
	}
	if err := requireReadableRow(ctx, faceGateOf(m), row.ID, []*entity.Entity{row}); err != nil {
		return UpdateGrant{}, err
	}
	if err := m.authorizeAndAudit(ctx, entityUpdateRequest(row.Type, row.Ref())); err != nil {
		return UpdateGrant{}, err
	}
	return UpdateGrant{m: m, typ: row.Type, ref: row.Ref(), who: principal.From(ctx)}, nil
}

// UpdateGrant records that [Manager.AuthorizeUpdate] allowed one principal
// to update one row through one Manager. Only AuthorizeUpdate makes one: its
// fields are unexported, so a caller cannot build a grant for a write that
// was not authorized, and the zero value writes nothing.
//
// It is not a ctx flag on purpose. A flag on ctx would travel to every
// write made on that ctx, including Lua, MCP and CLI writes that never
// asked. A grant is passed by the one caller that asked, to the one write
// it asked for.
type UpdateGrant struct {
	m   *Manager
	typ string
	ref entity.Ref
	who principal.Principal
}

// PatchEntity uses the grant's authorization only for the same principal,
// row type, ID and face. Other writes reauthorize. A zero grant is invalid.
// Read, lock and field gates, validation, automation, audit and cascade still
// run. The transaction rechecks mutable field decisions even when the caller
// checked fields before invoking this method.
func (g UpdateGrant) PatchEntity(ctx context.Context, id string, p entity.Patch) (*entity.UpdateResult, error) {
	if g.m == nil {
		return nil, errors.New("entitymanager: UpdateGrant.PatchEntity: grant not made by AuthorizeUpdate")
	}
	return patchEntity(ctx, g.m, id, p, patchPre{grant: &g, recheck: true})
}

// covers reports whether g authorizes m's update of stored under ctx.
func (g *UpdateGrant) covers(ctx context.Context, m *Manager, stored *entity.Entity) bool {
	return g != nil && g.m == m && g.typ == stored.Type && g.ref == stored.Ref() &&
		g.who.Equal(principal.From(ctx))
}

// patchPre is what one patch attempt checks before it writes, beyond the
// read gate and the ACL.
type patchPre struct {
	// check, when set, runs on the raw stored row before authorization, so
	// a face the caller cannot see fails like a missing one (see
	// [VersionTags.WriteAsSeen]).
	check func(stored *entity.Entity) error
	// grant, when it covers the stored row, replaces the attempt's ACL
	// check: [Manager.AuthorizeUpdate] already asked it.
	grant *UpdateGrant
	// recheck asks the field gate's [FieldWriteGate.WriteRecheck] inside
	// the write transaction even on a handle that is not [FieldGated]. The
	// caller checked the fields itself before the write, as the data-entry
	// handlers do, and wants the part of that verdict another writer can
	// change asked again at the write (TKT-XI7IDBS).
	recheck bool
}

// entityUpdateRequest is the authorization question for updating the entity
// of type entityType at ref. Every update path builds it here so the early
// check ([Manager.AuthorizeUpdate]) and the write cannot ask different
// questions.
//
// The face comes from ref, because that is the row the store writes. A zero
// face would authorize a faced write against the default face, so a role
// holding only a bare `update: [policy]` grant could write
// `policy@published` (BUG-Y0GNSB).
func entityUpdateRequest(entityType string, ref entity.Ref) acl.WriteRequest {
	return acl.WriteRequest{
		Op:      acl.OpUpdate,
		Subject: acl.NewEntitySubject(entityType, ref.ID, ref.Face),
	}
}

// patchWithRetry runs one patch attempt, and with pinToRead retries it a
// bounded number of times when another writer lands between its read and
// its write. A free function so [Attachments.StampAttachments] shares the
// loop without adding a Manager method.
func patchWithRetry(
	ctx context.Context, pinToRead bool, once func(pinToRead bool) (*entity.UpdateResult, error),
) (*entity.UpdateResult, error) {
	for attempt := 1; ; attempt++ {
		res, err := once(pinToRead)
		if pinToRead && isVersionConflict(err) && attempt < retryLimit(err) {
			if berr := casBackoff(ctx, attempt); berr != nil {
				return nil, berr
			}
			continue
		}
		return res, err
	}
}

// patchEntityOnce is one attempt of [Manager.PatchEntity]. With pinToRead the
// write is conditional on the version of the row it read, rather than on
// p.ExpectedVersion. fileProp names the one file property the write may
// change; only [Attachments.StampAttachments] passes one. pre holds the
// attempt's extra checks; see [patchPre].
func (m *Manager) patchEntityOnce(
	ctx context.Context, id string, p entity.Patch, pinToRead bool, fileProp string, pre patchPre,
) (*entity.UpdateResult, error) {
	stored, updated, p, err := mergePatch(ctx, m, id, p, fileProp, pre)
	if err != nil {
		return nil, err
	}

	expected := p.ExpectedVersion
	if pinToRead {
		expected = string(store.VersionOf(stored))
	}
	var txCheck func(context.Context) error
	var refused error
	if fieldGated(m) || (pre.recheck && !m.bypassACL && !m.cascadeWrite) {
		if recheck := m.deps.FieldGate.WriteRecheck(ctx, stored, p.Properties, p.MetaUnset); recheck != nil {
			txCheck = func(txCtx context.Context) error {
				refused = recheck(txCtx)
				return refused
			}
		}
	}
	res, err := m.updateCore(ctx, updated, stored, expected, txCheck, fileProp == "")
	if refused != nil {
		_ = recordFieldDenial(ctx, m, stored, refused)
	}
	return res, err
}

// mergePatch reads the row id names, runs every check a patch needs before
// its merged state is judged, and merges p onto the row. It writes nothing.
// It returns the stored row, the merged one and p with its row ops resolved.
func mergePatch(
	ctx context.Context, m *Manager, id string, p entity.Patch, fileProp string, pre patchPre,
) (stored, updated *entity.Entity, resolved entity.Patch, err error) {
	stored, getErr := m.getEntityByRef(ctx, id)
	if getErr != nil && !errors.Is(getErr, store.ErrNotFound) {
		return nil, nil, p, fmt.Errorf("entitymanager: read %s: %w", id, getErr)
	}
	if getErr != nil {
		return nil, nil, p, newEntityNotFound(id)
	}
	if rErr := requireReadableRow(ctx, faceGateOf(m), id, []*entity.Entity{stored}); rErr != nil {
		if errors.Is(rErr, ErrEntityNotFound) {
			return nil, nil, p, newEntityNotFound(id)
		}
		return nil, nil, p, rErr
	}
	if pre.check != nil {
		if err := pre.check(stored); err != nil {
			return nil, nil, p, err
		}
	}

	if stored.IsLocked() {
		return nil, nil, p, fmt.Errorf("entitymanager: PatchEntity: entity %s has inaccessible fields", id)
	}

	if !pre.grant.covers(ctx, m, stored) {
		if err := m.authorizeAndAudit(ctx, entityUpdateRequest(stored.Type, stored.Ref())); err != nil {
			return nil, nil, p, err
		}
	}

	p, rowErr := gatedRowOps(ctx, m, stored, p, pre.recheck)
	if rowErr != nil {
		return nil, nil, p, rowErr
	}

	if fieldGated(m) {
		if err := checkFieldWrite(ctx, m, stored, p.Properties, p.MetaUnset); err != nil {
			return nil, nil, p, err
		}
	}
	if err := checkContentWrite(ctx, m, stored, p.Content, pre.recheck); err != nil {
		return nil, nil, p, err
	}
	if err := rejectComputedPatch(m.deps, stored.Type, p.Properties, p.MetaUnset); err != nil {
		return nil, nil, p, err
	}
	if err := rejectFilePatch(m.deps.Meta, stored, p, fileProp); err != nil {
		return nil, nil, p, err
	}

	updated = stored.Clone()
	p.Apply(updated)
	pinStoredFileValues(m.deps.Meta, stored, updated, fileProp)
	if err := rejectExternalRefChanges(m.deps.Meta, stored, updated, p.WriteExternalRefs); err != nil {
		return nil, nil, p, err
	}
	return stored, updated, p, nil
}

// updateCore runs the shared post-authorization pipeline for whole and
// partial updates. The caller supplies the raw previous row. Audit and the
// update hook join the store write before cascade dispatch.
func (m *Manager) updateCore(
	ctx context.Context, e, oldEntity *entity.Entity, expectedVersion string, txCheck func(context.Context) error,
	runHook bool,
) (*entity.UpdateResult, error) {
	u := &updateWork{m: m, old: oldEntity, e: e, expectedVersion: expectedVersion}
	if err := u.compute(ctx, runHook); err != nil {
		return nil, err
	}
	if err := u.judgeFinal(ctx); err != nil {
		return nil, err
	}
	ctx, op, err := u.saveUpdate(ctx, txCheck)
	defer op.finish(ctx, m.deps, err)
	if err != nil {
		return nil, err
	}
	return u.followUp(ctx)
}

func (m *Manager) processUpdateAutomation(
	ctx context.Context, e, oldEntity *entity.Entity,
) (*triggers.Result, bool, error) {
	if m.deps.Automation.Engine == nil {
		return nil, false, nil
	}
	result := m.deps.Automation.Engine.Process(ctx, triggers.Event{
		Type:      triggers.EventEntityUpdated,
		Entity:    e,
		OldEntity: oldEntity,
	})
	if !result.HasWrites() {
		return result, true, nil
	}
	writes := result.Writes()
	if err := rejectComputedPresent(m.deps, e.Type, writeNames(writes)); err != nil {
		return nil, true, err
	}
	if err := rejectExternalRefPresent(m.deps.Meta, e.Type, writeNames(writes)); err != nil {
		return nil, true, err
	}
	writes.Apply(e)
	if err := m.deps.Computed.Evaluate(ctx, e); err != nil {
		return nil, true, err
	}
	return result, true, nil
}

// updateWrite returns the store write of updateCore: the row, its audit
// record and the update hook, in one transaction where there is one.
func updateWrite(m *Manager, e, oldEntity *entity.Entity, expectedVersion, summary string,
) func(context.Context, store.Store) error {
	return func(ctx context.Context, st store.Store) error {
		prior, perr := priorRow(ctx, m.deps, st, e, oldEntity)
		if perr != nil {
			return perr
		}
		if _, werr := st.UpdateEntityIf(ctx, e, store.UpdateCondition{
			ExpectedVersion: store.EntityVersion(expectedVersion),
		}); werr != nil {
			return werr
		}
		if aerr := recordUpdateAudit(ctx, m.deps, st, oldEntity, e, summary); aerr != nil {
			return aerr
		}
		return runUpdateHook(ctx, m.deps, st, prior, e)
	}
}

// updateWriteError maps the error of an update's store write: a validation
// or unique conflict as a refusal, anything else wrapped.
func updateWriteError(err error, hook hookApplied) error {
	var invalid *ValidationError
	var forbidden *acl.ForbiddenError
	if errors.As(err, &invalid) || errors.As(err, &forbidden) {
		return err
	}
	if ok, mapped := mapUniquePropertyConflict(err); ok {
		return mapped
	}
	if len(hook.changed) > 0 && isVersionConflict(err) {
		err = &hookedConflictError{err: err}
	}
	return fmt.Errorf("write entity: %w", err)
}
