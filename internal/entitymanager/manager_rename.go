package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// authorizeRename authorizes the rename of the family id, adding each
// allowed subject to authorized.
//
// A row of a faced type is authorized ONCE per type, at family level
// ([acl.NewFamilySubject]): the rename moves every face, hidden ones
// included, so the decision comes from the principal's `rename:` grants and
// never from which faces are stored. Authorizing each stored face made the
// refusal depend on faces the caller cannot read, which disclosed that a
// hidden face exists. A faceless row keeps its per-row check, since its one
// row is the whole family.
func (m *Manager) authorizeRename(
	ctx context.Context, id string, family []*entity.Entity, authorized familyAuthorization,
) error {
	for _, e := range family {
		if len(metamodel.FacesOf(m.deps.Meta, e.Type)) == 0 {
			if err := m.authorizeFamily(ctx, acl.OpRename, id, []*entity.Entity{e}, authorized); err != nil {
				return err
			}
			continue
		}
		key := familyFace{typ: e.Type, family: true}
		if authorized[key] {
			continue
		}
		if err := m.authorizeAndAudit(ctx, acl.WriteRequest{
			Op:      acl.OpRename,
			Subject: acl.NewFamilySubject(e.Type, id),
		}); err != nil {
			return err
		}
		authorized[key] = true
	}
	return nil
}

// RenameEntity changes an entity's ID and rewrites all incident
// relations. **No automation, no cascade, no metamodel re-validation
// of the post-rename state** (preserved verbatim from pre-refactor
// workspace behavior).
//
// If opts.DryRun is true, no changes are persisted and no rename record
// is written. A dry run is authorized like the rename, so a denial still
// writes its denied-write record.
func (m *Manager) RenameEntity(
	ctx context.Context, oldID, newID string, opts entity.RenameOptions,
) (*entity.RenameResult, error) {
	ctx = withStoreAttribution(ctx)
	family, err := familyRows(ctx, m.deps.Store, oldID)
	if err != nil {
		return nil, fmt.Errorf("rename: load entity %q: %w", oldID, err)
	}
	if rErr := requireReadableRow(ctx, faceGateOf(m), oldID, family); rErr != nil {
		return nil, rErr
	}
	if mErr := requireManualID(m.deps.Meta, family); mErr != nil {
		return nil, mErr
	}
	authorized := make(familyAuthorization, len(family))
	if aclErr := m.authorizeRename(ctx, oldID, family, authorized); aclErr != nil {
		return nil, aclErr
	}
	gate := faceGateOf(m)
	visible := 0
	if gate != nil {
		n, cErr := readableRelationCount(ctx, gate, m.deps.Store, oldID)
		if cErr != nil {
			slog.Error("entitymanager: count visible relations for a rename", "id", oldID, "error", cErr)
			return nil, fmt.Errorf("rename %s: %w", oldID, errRelationCheck)
		}
		visible = n
	}
	if opts.DryRun {
		if err := checkRenameGuard(ctx, m.deps, oldID); err != nil {
			return nil, err
		}
		res, err := renameEntity(ctx, m.deps.Store, oldID, newID, opts)
		if err != nil {
			return nil, err
		}
		if gate != nil {
			res.RelationsUpdated = visible
		}
		return res, nil
	}
	renameUndo, gErr := guardRename(ctx, m, oldID, newID)
	if gErr != nil {
		return nil, gErr
	}

	r := familyRename{m: m, oldID: oldID, newID: newID, authorized: authorized}
	if m.deps.Observers.RelationVersions != nil {
		r.preRenameRels = collectRenameAffectedRelations(ctx, m.deps.Store, oldID)
	}

	var (
		res     *entity.RenameResult
		renamed []*entity.Entity
	)
	txErr := auditTx(ctx, m.deps, true, func(txCtx context.Context, tx store.Store) error {
		var rErr error
		if res, renamed, rErr = r.inTx(txCtx, tx); rErr != nil {
			return rErr
		}
		return r.audit(txCtx, tx, renamed)
	})
	if txErr != nil {
		recordRenameRefusal(ctx, m, oldID, txErr)
		if res != nil && !store.TxRollsBack(m.deps.Store) && !familyStillStored(ctx, m.deps.Store, oldID) {
			_ = r.audit(ctx, m.deps.Store, renamed)
			r.record(ctx, renamed)
		}
		undoFailedRename(ctx, m, renameUndo)
		return nil, txErr
	}
	r.record(ctx, renamed)
	if gate != nil {
		res.RelationsUpdated = visible
	}
	return res, nil
}

// requireManualID refuses to rename a family whose type generates its ids.
// An unknown type is refused too: nothing declares its ids hand-typed.
func requireManualID(meta *metamodel.Metamodel, family []*entity.Entity) error {
	for _, e := range family {
		def, ok := meta.GetEntityDef(e.Type)
		if !ok || !def.IsManualID() {
			return fmt.Errorf("%w (type %q)", ErrRenameNotSupported, e.Type)
		}
	}
	return nil
}

// familyRename is one non-dry-run RenameEntity: the ids, the faces
// authorized so far, and the incident relations captured before the rename.
// It keeps the rename's Tx body and its logging off Manager.
type familyRename struct {
	m            *Manager
	oldID, newID string
	// conversionName and conversionFrom are set when a conversion records
	// the rename: its audit record is a convert-entity naming the old type.
	conversionName, conversionFrom string
	// prevFaces maps a converted row's face to the face it came from.
	prevFaces     map[entity.Face]entity.Face
	authorized    familyAuthorization
	preRenameRels []*entity.Relation
	// rewritten lists the other bodies the store rewrote to name newID.
	rewritten []entity.MentionRewrite
}

// inTx rechecks the family, renames it and authorizes any additional faces
// the store moved under the original ID. A filesystem watcher can publish
// an external edit even while the transaction holds the writer lock.
// Return moved rows even on a subsequent failure so a caller can record
// changes on a backend without rollback.
func (r *familyRename) inTx(
	ctx context.Context, tx store.Store,
) (*entity.RenameResult, []*entity.Entity, error) {
	family, err := familyRows(ctx, tx, r.oldID)
	if err != nil {
		return nil, nil, fmt.Errorf("rename: load entity %q: %w", r.oldID, err)
	}
	if mErr := requireManualID(r.m.deps.Meta, family); mErr != nil {
		return nil, nil, mErr
	}
	r.authorized.forgetRowDependent(r.m.deps.ACL)
	if aErr := r.m.authorizeRename(ctx, r.oldID, family, r.authorized); aErr != nil {
		return nil, nil, aErr
	}
	if gErr := checkRenameGuard(ctx, r.m.deps, r.oldID); gErr != nil {
		return nil, nil, gErr
	}
	res, err := renameEntity(ctx, tx, r.oldID, r.newID, entity.RenameOptions{})
	if err != nil {
		return nil, nil, err
	}
	r.rewritten = res.MentionsRewritten
	renamed, err := familyRows(ctx, tx, r.newID)
	if err != nil {
		return res, nil, fmt.Errorf("rename: load renamed entity %q: %w", r.newID, err)
	}
	if aErr := r.m.authorizeRename(ctx, r.oldID, renamed, r.authorized); aErr != nil {
		return res, renamed, aErr
	}
	return res, renamed, nil
}

// familyStillStored reports whether any face of id is still stored. A read
// error counts as stored, so a rename is never recorded on a guess.
func familyStillStored(ctx context.Context, st store.Store, id string) bool {
	family, err := familyRows(ctx, st, id)
	if err != nil {
		slog.Error("entitymanager: cannot tell whether a failed rename moved the entity",
			"id", id, "error", err)
		return true
	}
	return len(family) > 0
}

// errRenameUnaudited is a rename whose renamed rows could not be read for
// its audit records. It rolls the rename back.
var errRenameUnaudited = errors.New("entitymanager: rename: no renamed rows to audit")

// audit writes the audit records of a rename on st, the transaction view
// it ran on: one rename (or convert) record per moved face, then one record
// per other body the store rewrote.
func (r *familyRename) audit(ctx context.Context, st store.Store, renamed []*entity.Entity) error {
	if len(renamed) == 0 {
		if auditsInTx(r.m.deps) {
			return errRenameUnaudited
		}
		slog.Error("audit.write_failed",
			"stage", "rename-postfetch",
			"new_id", r.newID,
			"error", "renamed faces could not be read")
	}
	for _, e := range renamed {
		var err error
		if r.conversionFrom != "" {
			oldFace, moved := r.prevFaces[e.Face]
			if !moved {
				oldFace = e.Face
			}
			err = recordConversionAudit(ctx, r.m, st, r.conversionName, r.oldID, r.conversionFrom, oldFace, e)
		} else {
			err = r.m.recordRenameAudit(ctx, st, r.oldID, e)
		}
		if err != nil {
			return err
		}
	}
	for _, rw := range r.rewritten {
		if rw.ID == r.newID {
			continue
		}
		if err := recordMentionRewriteAudit(ctx, r.m, st, r.oldID, r.newID, rw); err != nil {
			return err
		}
	}
	return nil
}

// record writes the versions of a rename that happened: one rename version
// per moved face, since each face is its own version lineage, then the alias
// rewrite and the relation rename versions, which are per family. The audit
// records were written in the transaction ([familyRename.audit]).
func (r *familyRename) record(ctx context.Context, renamed []*entity.Entity) {
	m, oldID, newID, preRenameRels := r.m, r.oldID, r.newID, r.preRenameRels
	for _, e := range renamed {
		rec := store.VersionInput{Op: store.VersionOpRename, PrevID: oldID, ContentAt: e.UpdatedAt}
		if source, ok := r.prevFaces[e.Face]; ok && source != e.Face {
			rec.PrevFace, rec.HasPrevFace = source, true
		}
		recordVersion(ctx, m, rec, e)
	}

	m.deps.Observers.renamed(ctx, oldID, newID)

	if len(preRenameRels) > 0 {
		renameTB := "rename-entity:" + oldID + "->" + newID
		for _, rel := range preRenameRels {
			newFrom, newTo := rel.From, rel.To
			if newFrom == oldID {
				newFrom = newID
			}
			if newTo == oldID {
				newTo = newID
			}
			after := &entity.Relation{
				From: newFrom, Type: rel.Type, To: newTo,
				Properties: rel.Properties, Content: rel.Content,
			}
			m.recordRelationVersion(ctx, store.VersionOpRename, after, 0, rel.From, rel.To, renameTB)
		}
	}
}

// collectRenameAffectedRelations gathers the incident relations of id (both
// directions) with their content, for pre-rename version capture. Self-
// referential relations appear once (outgoing). Errors are swallowed — a
// best-effort capture must never fail the rename.
func collectRenameAffectedRelations(ctx context.Context, st store.Store, id string) []*entity.Relation {
	seen := make(map[string]struct{})
	out := make([]*entity.Relation, 0)
	for _, dir := range []store.Direction{store.DirectionOutgoing, store.DirectionIncoming} {
		for r, err := range st.ListRelations(ctx, store.RelationQuery{EntityID: id, Direction: dir}) {
			if err != nil {
				continue
			}
			key := r.From + "\x00" + r.Type + "\x00" + r.To
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, r)
		}
	}
	return out
}
