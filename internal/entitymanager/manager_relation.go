package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/templating"
)

// CreateRelation creates the relation key names, validating endpoints and
// the relation-type tuple against the metamodel. key.FromFace is the tail,
// part of the relation's identity: two edges on one triple with different
// tails are two relations (BUG-64MU2Q). An edge whose endpoint types the
// relation does not allow is refused with [*InvalidRelationError].
//
// It raises relation_created for the relation's source; see
// [fireRelationEvent]. A trigger's property writes share the relation's
// transaction, and its other outputs run after the commit.
func (m *Manager) CreateRelation(
	ctx context.Context, key entity.RelationKey, opts entity.RelationOptions,
) (*entity.Relation, error) {
	ctx = withStoreAttribution(ctx)
	rel, err := prepareRelationCreate(ctx, m, key, opts)
	if err != nil {
		return nil, err
	}
	if err := checkRelationMetaWrite(ctx, m, key, opts.Properties, nil); err != nil {
		return nil, err
	}
	ctx, spendErr := spendRelationBudget(ctx, m.deps, triggers.EventRelationCreated, key.Type)
	if spendErr != nil {
		return nil, spendErr
	}
	if _, gErr := m.deps.Store.GetRelation(ctx, key); gErr == nil {
		return nil, fmt.Errorf("%w: %s --%s--> %s", ErrRelationAlreadyExists,
			entity.FormatStateRef(key.From, key.FromFace), key.Type, key.To)
	}
	if err := checkRelationCreate(ctx, m, key, nil); err != nil {
		return nil, err
	}

	ruled := relationWritesChecked(m.deps, key)
	scoped := m.deps.scopes.touches(key)
	adds := []entity.RelationKey{key}
	var clears scopeClears
	if scoped {
		if err := clears.prepass(ctx, m, adds, nil); err != nil {
			return nil, err
		}
	}
	create := func(ctx context.Context, st store.Store) error {
		var cleared []entity.RelationKey
		if scoped {
			var err error
			if cleared, err = clears.decide(ctx, m, st, adds, nil); err != nil {
				return err
			}
		}
		if ruled || relationWritesChecked(m.deps, cleared...) {
			if err := checkRelationRules(ctx, m.deps, st, adds, cleared); err != nil {
				return err
			}
		}
		if err := writeRelationCreate(ctx, st, m.deps.Meta, key, rel, nil); err != nil {
			return err
		}
		if err := m.recordRelationAudit(ctx, st, audit.OpCreateRelation, rel, "created"); err != nil {
			return err
		}
		if err := clears.apply(ctx, m, st); err != nil {
			return err
		}
		return fireRelationEvent(ctx, m, st, triggers.EventRelationCreated, rel)
	}
	inTx := relTypeIsOrdered(m.deps.Meta, key.Type) || relTypeHasMax(m.deps.Meta, key.Type) ||
		metamodel.IsOwning(m.deps.Meta, key.Type) || ruled || scoped ||
		watchesRelation(m.deps, triggers.EventRelationCreated, key.Type)
	createErr := auditTx(ctx, m.deps, inTx, create)
	if createErr == nil {
		clears.version(ctx, m)
	}
	if createErr != nil {
		if errors.Is(createErr, store.ErrConflict) {
			return nil, fmt.Errorf("%w: %s --%s--> %s", ErrRelationAlreadyExists,
				entity.FormatStateRef(key.From, key.FromFace), key.Type, key.To)
		}
		return nil, createErr
	}
	return rel, nil
}

// prepareRelationCreate runs everything a relation create checks before it
// writes: the face, the ACL, both endpoints and the relation-type tuple. It
// returns the relation to write, with the template and opts applied.
func prepareRelationCreate(
	ctx context.Context, m *Manager, key entity.RelationKey, opts entity.RelationOptions,
) (*entity.Relation, error) {
	source, srcErr := lookupSource(ctx, m, key.From, key.FromFace)
	return prepareRelationFrom(ctx, m, key, opts, source, srcErr, nil)
}

// prepareRelationFrom is [prepareRelationCreate] for a source the caller
// already looked up: source and srcErr are what lookupSource returned. A
// create of an entity with an edge from it passes the entity it is about to
// write, which a lookup could not see. A create of an entity with an edge
// to it passes that entity as created; otherwise created is nil and the
// target is looked up.
func prepareRelationFrom(
	ctx context.Context, m *Manager, key entity.RelationKey, opts entity.RelationOptions,
	source entityFamily, srcErr error, created *entityFamily,
) (*entity.Relation, error) {
	from, relType, to := key.From, key.Type, key.To
	if fErr := m.deps.requireRelationFaceFor(relType, source.typ, key.FromFace); fErr != nil {
		return nil, fErr
	}
	if aclErr := m.authorizeAndAudit(ctx,
		RelationCreateRequest(m.deps.Meta, relType, source.typ, source.authID(from), key.FromFace)); aclErr != nil {
		return nil, aclErr
	}

	if srcErr != nil {
		return nil, missingEndpoint("source", from, srcErr)
	}
	var target entityFamily
	if created != nil {
		target = *created
	} else {
		var err error
		if target, err = requireVisibleTarget(ctx, m, to); err != nil {
			return nil, missingEndpoint("target", to, err)
		}
	}
	if vErr := metamodel.NewValidator(m.deps.Meta).ValidateRelation(relType, source.typ, target.typ); vErr != nil {
		return nil, &InvalidRelationError{Key: key, err: fmt.Errorf("invalid relation: %w", vErr)}
	}

	rel := entity.NewRelation(from, relType, to)
	rel.FromFace = key.FromFace

	tmpl, err := m.deps.Templater.RelationTemplate(ctx, relType)
	if err != nil {
		return nil, fmt.Errorf("load relation template: %w", err)
	}
	if tmpl != nil {
		rel.Properties = templating.ApplyRelation(rel.Properties, tmpl)
	}

	if len(opts.Properties) > 0 && rel.Properties == nil {
		rel.Properties = make(map[string]any)
	}
	maps.Copy(rel.Properties, opts.Properties)
	if opts.Content != nil {
		rel.Content = *opts.Content
	}
	return rel, nil
}

// writeRelationCreate is the write half of a relation create, on st: the
// cardinality bound, the owning rules, the managed order, then the store
// create.
//
// Edges in leaving are not counted against the bounds (ReplaceRelations).
func writeRelationCreate(
	ctx context.Context, st store.Store, meta *metamodel.Metamodel, key entity.RelationKey, rel *entity.Relation,
	leaving map[entity.RelationKey]bool,
) error {
	if err := checkRelationCapacity(ctx, st, meta, key, leaving, nil); err != nil {
		return err
	}
	if err := checkOwningEdgeLeaving(ctx, meta, st, key, leaving); err != nil {
		return err
	}
	if err := assignManagedOrder(ctx, st, meta, rel, key.Type); err != nil {
		return err
	}
	_, err := st.CreateRelation(ctx, key, &store.RelationData{
		Properties: rel.Properties,
		Content:    rel.Content,
	})
	return err
}

// missingEndpoint reports the lookup error of a relation endpoint. Only a
// genuine miss becomes [ErrEntityNotFound]; any other error is returned as is.
func missingEndpoint(side, id string, err error) error {
	if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return fmt.Errorf("%s %w: %s", side, ErrEntityNotFound, id)
}

// UpdateRelation merges new properties into the relation key names,
// applies MetaUnset, optionally replaces content, and persists. The tail in
// key addresses the edge exactly, as in [Manager.CreateRelation].
// **No automation, no metamodel re-validation.** A set
// [entity.RelationOptions.ExpectedVersion] is compared inside the store
// transaction, so the read-merge-write and the check see the same row.
func (m *Manager) UpdateRelation(
	ctx context.Context, key entity.RelationKey, opts entity.RelationOptions,
) (*entity.Relation, error) {
	ctx = withStoreAttribution(ctx)
	from, relType, to := key.From, key.Type, key.To
	source, srcErr := lookupSource(ctx, m, from, key.FromFace)
	if fErr := m.deps.requireRelationFaceFor(relType, source.typ, key.FromFace); fErr != nil {
		return nil, fErr
	}
	if aclErr := m.authorizeAndAudit(ctx,
		RelationUpdateRequest(m.deps.Meta, relType, source.typ, from, key.FromFace)); aclErr != nil {
		return nil, aclErr
	}
	if srcErr == nil {
		_, srcErr = requireVisibleTarget(ctx, m, to)
	}
	if srcErr != nil {
		if !errors.Is(srcErr, store.ErrNotFound) {
			return nil, srcErr
		}
		return nil, fmt.Errorf("%w: %s --%s--> %s", ErrRelationNotFound,
			entity.FormatStateRef(from, key.FromFace), relType, to)
	}
	opts, gateErr := checkRelationMetaUpdate(ctx, m, key, opts)
	if gateErr != nil {
		return nil, gateErr
	}

	relDef, hasDef := m.deps.Meta.Relations[relType]
	if opts.Position != nil {
		return moveRelation(ctx, m, key, relDef, hasDef, opts)
	}
	touchedOut := hasDef && relDef.OutgoingOrderProperty() != "" && touchesOrderKey(opts, relDef.OutgoingOrderProperty())
	touchedIn := hasDef && relDef.IncomingOrderProperty() != "" && touchesOrderKey(opts, relDef.IncomingOrderProperty())
	if hasDef {
		if err := validateOrderUpdate(opts, relDef); err != nil {
			return nil, err
		}
	}
	plan, err := planRenumber(ctx, m, key, relDef, opts, touchedOut, touchedIn)
	if err != nil {
		return nil, err
	}

	var rel *entity.Relation
	var oldProps map[string]any
	err = auditTx(ctx, m.deps, true, func(txCtx context.Context, view store.Store) error {
		var gErr error
		rel, gErr = view.GetRelation(txCtx, key)
		if gErr != nil {
			return fmt.Errorf("%w: %s --%s--> %s", ErrRelationNotFound,
				entity.FormatStateRef(from, key.FromFace), relType, to)
		}
		if opts.ExpectedVersion != "" {
			if got := store.RelationVersionOf(rel); got != store.EntityVersion(opts.ExpectedVersion) {
				return &store.VersionConflictError{
					ID:       fmt.Sprintf("%s --%s--> %s", entity.FormatStateRef(from, key.FromFace), relType, to),
					Expected: store.EntityVersion(opts.ExpectedVersion),
					Actual:   got,
				}
			}
		}

		oldProps = cloneProperties(rel.Properties)
		mergeRelationOptions(rel, opts)

		if _, wErr := view.UpdateRelation(txCtx, key, store.RelationData{
			Properties: rel.Properties,
			Content:    rel.Content,
		}); wErr != nil {
			return wErr
		}
		return m.recordRelationAudit(txCtx, view, audit.OpUpdateRelation, rel,
			updateRelationSummary(oldProps, rel.Properties))
	})
	if err != nil {
		return nil, err
	}

	m.runRenumberAfterUpdate(ctx, key, plan)

	return rel, nil
}

// mergeRelationOptions applies the property, unset and content changes of
// opts to rel.
func mergeRelationOptions(rel *entity.Relation, opts entity.RelationOptions) {
	if rel.Properties == nil && (len(opts.Properties) > 0 || len(opts.MetaUnset) > 0) {
		rel.Properties = make(map[string]any)
	}
	maps.Copy(rel.Properties, opts.Properties)
	for _, k := range opts.MetaUnset {
		delete(rel.Properties, k)
	}
	if opts.Content != nil {
		rel.Content = *opts.Content
	}
}

// DeleteRelation removes the exact edge named by key, including its tail,
// and raises relation_removed for its source. Only tail syntax is checked
// so edges from older schemas remain deletable. Authorization precedes the
// pre-delete snapshot and history capture.
func (m *Manager) DeleteRelation(ctx context.Context, key entity.RelationKey) error {
	return deleteRelation(ctx, m, key, "")
}

// deleteRelation is [Manager.DeleteRelation]. A non-empty expect makes it
// conditional on the relation's version, compared inside the delete's
// transaction ([deleteRelationIfVersion]).
func deleteRelation(ctx context.Context, m *Manager, key entity.RelationKey, expect store.EntityVersion) error {
	ctx = withStoreAttribution(ctx)
	from, face, relType := key.From, key.FromFace, key.Type
	if err := validTail(face); err != nil {
		return err
	}
	source, srcErr := lookupSource(ctx, m, from, face)
	if aclErr := m.authorizeAndAudit(ctx,
		RelationDeleteRequest(m.deps.Meta, relType, source.typ, from, face)); aclErr != nil {
		return aclErr
	}
	if srcErr == nil {
		_, srcErr = requireVisibleTarget(ctx, m, key.To)
	}
	if srcErr != nil {
		if !errors.Is(srcErr, store.ErrNotFound) {
			return srcErr
		}
		return fmt.Errorf("delete relation: %w", store.ErrNotFound)
	}
	if gateErr := checkStoredRelationRemove(ctx, m, key); gateErr != nil {
		if errors.Is(gateErr, store.ErrNotFound) {
			return fmt.Errorf("delete relation: %w", gateErr)
		}
		return gateErr
	}
	ctx, err := spendRelationBudget(ctx, m.deps, triggers.EventRelationRemoved, relType)
	if err != nil {
		return err
	}
	if expect != "" || relationWritesChecked(m.deps, key) || m.deps.scopes.touches(key) || auditsInTx(m.deps) ||
		watchesRelation(m.deps, triggers.EventRelationRemoved, relType) {

		return deleteRelationIfVersion(ctx, m, key, expect)
	}
	rel, getErr := m.deps.Store.GetRelation(ctx, key)
	if getErr == nil {
		m.recordRelationVersion(ctx, store.VersionOpDelete, rel, 0, "", "", "")
	}
	if err := m.deps.Store.DeleteRelation(ctx, key); err != nil {
		return fmt.Errorf("delete relation: %w", err)
	}
	if getErr == nil {
		_ = m.recordRelationAudit(ctx, m.deps.Store, audit.OpDeleteRelation, rel, "deleted")
	}
	return nil
}

// relTypeIsOrdered reports whether relType declares a managed order property
// on either side, so creating one reads its siblings.
func relTypeIsOrdered(meta *metamodel.Metamodel, relType string) bool {
	def, ok := meta.Relations[relType]
	return ok && (def.OutgoingOrderProperty() != "" || def.IncomingOrderProperty() != "")
}
