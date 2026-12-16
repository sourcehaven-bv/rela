package entitymanager

import (
	"context"
	"errors"
	"fmt"

	"log/slog"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// LinkedCreate is a create of one entity, an edge between it and an
// existing entity, and a write of the caller's, that [CreateLinked] commits
// in one store transaction.
type LinkedCreate struct {
	Entity  *entity.Entity
	Options entity.CreateOptions
	// Authored holds the properties the caller wrote, which pass the field
	// write gate. A value the operator's configuration supplies, such as a
	// recipe's literal, is not the caller's and is not gated, as an
	// automation's value is not.
	//
	// Nil: accepted — every property in Entity.Properties is the caller's.
	Authored map[string]any
	// RelateType, when set, is the type of an edge between the new entity
	// and an existing one: from the new entity to RelateTo, or from
	// RelateFrom to the new entity. Exactly one of the two is set. A
	// content-scoped edge leaves the face the entity is created at, or
	// RelateFromFace.
	RelateType     string
	RelateTo       string
	RelateFrom     string
	RelateFromFace entity.Face
	// RelateBestEffort keeps the entity when the edge fails, and reports
	// the failure in [LinkedResult.RelateErr]. Set it for a store whose
	// transaction cannot roll back, where failing would not undo the entity
	// anyway.
	RelateBestEffort bool
	// BeforeWrite, when set, runs in the transaction before anything is
	// written, on the transaction's view. An error writes nothing.
	BeforeWrite func(ctx context.Context, view store.Store) error
	// InTx, when set, runs in the transaction after the entity and the
	// edge are written, on the transaction's view. An error rolls the
	// transaction back where the store can.
	InTx func(ctx context.Context, view store.Store, created *entity.Entity) error
}

// LinkedResult is the outcome of [CreateLinked].
type LinkedResult struct {
	Create   *entity.CreateResult
	Relation *entity.Relation
	// RelateErr is the edge failure [LinkedCreate.RelateBestEffort] kept.
	RelateErr error
	// FollowUpErr is a failure of the steps after the commit: the
	// automations and the cascade. The entity and the edge stay written.
	FollowUpErr error
}

// CreateLinked creates lc.Entity, the edge lc names and lc.InTx's write in
// one [store.Store.Tx]. On a store with a real transaction (postgres,
// sqlite) they commit together or not at all. On the filesystem store the
// transaction only excludes other writers: an error after the entity is
// written leaves it written.
//
// Unlike [Manager.CreateRelation] it raises no relation event and judges no
// write-enforced relation rule for the new edge. The other checks of
// [Manager.CreateEntity] and CreateRelation run as the caller, before
// anything is written: the create ACL, the field
// gate, the relation ACL, the edge's existing end and the relation-type
// tuple. In the transaction, still before the entity write, it checks the
// existing end's cardinality bound and ownership rules, so a full bound
// writes nothing on a store that cannot roll back. The relation ACL runs
// before the new entity has an id. That is sound
// because the create of an edge without a source id is decided from the
// source type and the caller's global roles only: there is no stored row
// whose values a grant's `when:` could read.
//
// The audit records of the entity and the edge are written in the
// transaction, each after its row. The alias notification, the automations
// and the cascade run after the commit, as they do for CreateEntity. A
// failure there is [LinkedResult.FollowUpErr], not an error, because the
// writes are committed. When the transaction fails on a store that cannot
// roll back and the entity stays written, those steps still run for it, and
// the error is a *[KeptEntityError]. A
// failed check, and a refused entity write, are reported so that
// [WroteNothing] knows them.
//
// A package function rather than a Manager method: Manager is at its
// method cap.
func CreateLinked(ctx context.Context, m *Manager, lc LinkedCreate) (*LinkedResult, error) {
	ctx = withStoreAttribution(ctx)
	t, err := prepareLinkedCreate(ctx, m, lc)
	if err != nil {
		return nil, beforeWriteError{err}
	}
	opts := lc.Options
	nested := store.TxView(ctx) != nil
	opCtx, op, err := beginCreate(ctx, m.deps, lc.Entity.Type)
	if err != nil {
		return nil, beforeWriteError{err}
	}
	err = auditTx(opCtx, m.deps, true, func(txCtx context.Context, view store.Store) error {
		return t.run(txCtx, view)
	})
	if err != nil {
		// On a store that rolls back nothing stayed, and a read-back could
		// find another caller's create that took the freed id. Inside a
		// joined transaction the follow-ups wait for its end, as on success.
		stayed := t.created != nil && !store.TxRollsBack(m.deps.Store)
		kept := stayed && nested && deferFinishCreate(ctx, m, t, opts.SkipAutomation)
		if stayed && !kept {
			kept = finishKept(ctx, m, t.created, t.warnings, opts.SkipAutomation)
		}
		op.finish(ctx, m.deps, err)
		if kept {
			return nil, &KeptEntityError{Entity: t.created, Err: err}
		}
		return nil, err
	}
	out := t.out
	// The delete versions of cleared edges go through the outer store, so
	// inside a joined transaction they wait for its commit.
	after := afterCommitCtx(ctx)
	if !nested || !onCommit(ctx, func(context.Context) { t.scope.version(after, m) }) {
		t.scope.version(ctx, m)
	}
	if nested && deferFinishCreate(ctx, m, t, opts.SkipAutomation) {
		out.Create = &entity.CreateResult{Entity: t.created, Warnings: t.warnings}
		out.Relation = t.written
		return out, nil
	}
	out.Create, out.FollowUpErr = finishCreate(ctx, m, t.created, t.warnings, opts.SkipAutomation)
	op.finish(ctx, m.deps, nil)
	out.Relation = t.written
	return out, nil
}

// deferFinishCreate queues the follow-ups of a create made inside a
// transaction CreateLinked joined, to run once that transaction ends with
// the entity written. Run at once, they would act on a create that is not
// committed yet, and on sqlite a follow-up that opens its own transaction
// would wait for the write lock the joined one holds. A follow-up error is
// logged: the caller has its result by then. It reports false when the
// transaction keeps no list of follow-ups, and the caller runs them at
// once.
func deferFinishCreate(ctx context.Context, m *Manager, t *linkedCreate, skipAutomation bool) bool {
	after := afterCommitCtx(ctx)
	return onCommit(ctx, func(context.Context) {
		finishKept(after, m, t.created, t.warnings, skipAutomation)
	})
}

// linkedCreate is one [CreateLinked] call: what it prepared before the
// transaction, and what the transaction wrote.
type linkedCreate struct {
	m  *Manager
	lc LinkedCreate
	// key and rel are the edge, with the new entity's end blank until the
	// entity is written. Nil rel: no edge.
	key entity.RelationKey
	rel *entity.Relation

	out      *LinkedResult
	created  *entity.Entity
	warnings []entity.Warning
	written  *entity.Relation
	// scope is the out-of-scope edges the edge's write clears.
	scope scopeClears
	// args are the entity's createCore options, with any before-save hook
	// already run, outside the transaction.
	args createCoreOpts
}

// prepareLinkedCreate runs the checks that need no transaction: the
// entity's create checks, and the edge's when there is one.
func prepareLinkedCreate(ctx context.Context, m *Manager, lc LinkedCreate) (*linkedCreate, error) {
	e := lc.Entity
	if e == nil {
		return nil, errors.New("entitymanager: CreateLinked: entity is nil")
	}
	authored := lc.Authored
	if authored == nil {
		authored = e.Properties
	}
	if err := prepareCreate(ctx, m, e, lc.Options, authored); err != nil {
		return nil, err
	}
	t := &linkedCreate{m: m, lc: lc, out: &LinkedResult{}, args: createCoreArgs(m, e, lc.Options)}
	if err := hookCreate(ctx, m, e.Type, &t.args); err != nil {
		return nil, err
	}
	if lc.RelateType != "" {
		var err error
		if t.key, t.rel, err = prepareLinkedRelation(ctx, m, lc); err != nil {
			return nil, &RelationCreateError{Key: t.key, Err: err}
		}
		if scopeErr := t.scope.prepass(ctx, m, []entity.RelationKey{t.key}, nil); scopeErr != nil {
			return nil, scopeErr
		}
	}
	return t, nil
}

// run is the transaction: BeforeWrite, the edge's checks, the entity, the
// edge, then InTx. txCtx carries view ([store.ContextWithTxView]).
func (t *linkedCreate) run(txCtx context.Context, view store.Store) error {
	if t.lc.BeforeWrite != nil {
		if err := t.lc.BeforeWrite(txCtx, view); err != nil {
			return beforeWriteError{err}
		}
	}
	relate, err := t.checkRelation(txCtx, view)
	if err != nil {
		return err
	}
	deps := t.m.deps
	deps.Store = view
	c, w, err := createCore(txCtx, deps, t.lc.Entity.Type, t.args)
	if err != nil {
		if isCreateHookError(err) {
			// The row is written: on a store that cannot roll back it stays.
			t.created, t.warnings = c, w
			return err
		}
		if isEntityStoreWriteError(err) {
			return err
		}
		// A refusal: createCore's only write is the entity row, and it was
		// refused.
		return beforeWriteError{err}
	}
	t.created, t.warnings = c, w
	if relate {
		if err := t.writeRelation(txCtx, view, c.ID); err != nil {
			return err
		}
	}
	if t.lc.InTx != nil {
		return t.lc.InTx(txCtx, view, c)
	}
	return nil
}

// checkRelation runs the edge's checks before the entity write, and
// reports whether the edge is still to be written. A best-effort edge that
// fails them is dropped and recorded on the result.
func (t *linkedCreate) checkRelation(ctx context.Context, view store.Store) (bool, error) {
	if t.rel == nil {
		return false, nil
	}
	err := checkLinkedRelation(ctx, view, t.m, t.key)
	if err == nil {
		err = t.checkScope(ctx, view)
	}
	switch {
	case err == nil:
		return true, nil
	case t.lc.RelateBestEffort:
		t.out.RelateErr = err
		return false, nil
	default:
		return false, beforeWriteError{err}
	}
}

// checkScope runs the scope check of the edge before the entity write, with
// the new end blank: the new entity has no edges, so only the existing end's
// scoped edges can be affected (TKT-5GK80Q9). The edges it clears go
// through the relation rules like any removed edge.
func (t *linkedCreate) checkScope(ctx context.Context, view store.Store) error {
	adds := []entity.RelationKey{t.key}
	cleared, err := t.scope.decide(ctx, t.m, view, adds, nil)
	if err != nil || len(cleared) == 0 {
		return err
	}
	if relationWritesChecked(t.m.deps, cleared...) {
		return checkRelationRules(ctx, t.m.deps, view, nil, cleared)
	}
	return nil
}

// writeRelation fills in the new entity's end of the edge and writes it.
func (t *linkedCreate) writeRelation(ctx context.Context, view store.Store, id string) error {
	if t.lc.RelateFrom != "" {
		t.key.To, t.rel.To = id, id
	} else {
		t.key.From, t.rel.From = id, id
	}
	if err := writeLinkedRelation(ctx, view, t.m, t.key, t.rel); err != nil {
		if !t.lc.RelateBestEffort {
			return err
		}
		t.out.RelateErr = err
		return nil
	}
	t.written = t.rel
	// A failed record fails the create even when the edge is best effort:
	// the edge is written, and must not stay without its record.
	if err := t.m.recordRelationAudit(ctx, view, audit.OpCreateRelation, t.rel, "created"); err != nil {
		return err
	}
	return t.scope.apply(ctx, t.m, view)
}

// finishKept runs the post-commit steps of [CreateLinked] for an entity
// that a failed transaction left written, on a store that cannot roll
// back, and reports whether it stayed. On a store that rolled back the
// entity is gone and nothing runs. Their failures are logged: the caller
// already gets the transaction's error.
func finishKept(
	ctx context.Context, m *Manager, created *entity.Entity, warnings []entity.Warning, skipAutomation bool,
) bool {
	if _, err := m.deps.Store.GetEntity(ctx, created.Ref()); err != nil {
		return false
	}
	if _, err := finishCreate(ctx, m, created, warnings, skipAutomation); err != nil {
		// An automation or validation error can quote a property value,
		// so the error itself stays at debug level.
		slog.WarnContext(ctx, "entitymanager: a step after a create failed", "entity", created.ID)
		slog.DebugContext(ctx, "entitymanager: create follow-up error", "entity", created.ID, "error", err)
	}
	return true
}

// KeptEntityError is a create failure after which the entity stays written.
// [CreateLinked] returns it when the transaction failed after the
// entity write, on a store that cannot roll back; the entity's audit record
// and automations ran. [Manager.CreateEntity] returns it when the write of
// the on-create automation's values was refused; the entity stays as the
// caller sent it. Both return it when a [CreateHook] failed after the
// entity write on a store that cannot roll back.
type KeptEntityError struct {
	// Entity is the entity that stayed. Nil: never.
	Entity *entity.Entity
	Err    error
}

func (e *KeptEntityError) Error() string {
	return fmt.Sprintf("%s was created, but the rest of the create failed: %v", e.Entity.ID, e.Err)
}

func (e *KeptEntityError) Unwrap() error { return e.Err }

// prepareLinkedRelation runs the relation checks of lc before the new
// entity has an id. It returns the edge's key and relation with the new
// end still blank. The checks read only the new end's type and tail.
func prepareLinkedRelation(
	ctx context.Context, m *Manager, lc LinkedCreate,
) (entity.RelationKey, *entity.Relation, error) {
	e, opts := lc.Entity, lc.Options
	created := entityFamily{id: opts.ID, typ: e.Type, faces: []entity.Face{opts.Face}}
	switch {
	case lc.RelateTo != "" && lc.RelateFrom == "":
		key := entity.RelationKey{
			From: opts.ID, FromFace: relationTail(m, lc.RelateType, opts.Face), Type: lc.RelateType, To: lc.RelateTo,
		}
		rel, err := prepareRelationFrom(ctx, m, key, entity.RelationOptions{}, created, nil, nil)
		if err != nil {
			return key, nil, err
		}
		row, err := rowToCreate(ctx, m, e, opts)
		if err != nil {
			return key, nil, err
		}
		return key, rel, checkRelationCreate(ctx, m, key, row)
	case lc.RelateFrom != "" && lc.RelateTo == "":
		key := entity.RelationKey{
			From: lc.RelateFrom, FromFace: relationTail(m, lc.RelateType, lc.RelateFromFace),
			Type: lc.RelateType, To: opts.ID,
		}
		source, srcErr := lookupSource(ctx, m, key.From, key.FromFace)
		rel, err := prepareRelationFrom(ctx, m, key, entity.RelationOptions{}, source, srcErr, &created)
		if err != nil {
			return key, nil, err
		}
		return key, rel, checkRelationCreate(ctx, m, key, nil)
	default:
		return entity.RelationKey{}, nil, errors.New(
			"entitymanager: CreateLinked: set exactly one of RelateTo and RelateFrom")
	}
}

// CheckLinkedRelation runs the checks [CreateLinked] makes on lc's edge
// before anything is written: the relation ACL, the existing end, the types
// and, on a [FieldGated] handle, the `relations:` rules. It writes nothing but
// the denied-write record of a refusal. A caller that creates the entity and
// the edge in two writes asks it first, so that a refused edge leaves no
// entity behind. The edge's own write asks again, on the stored row.
func CheckLinkedRelation(ctx context.Context, m *Manager, lc LinkedCreate) error {
	if lc.Entity == nil {
		return errors.New("entitymanager: CheckLinkedRelation: entity is nil")
	}
	_, _, err := prepareLinkedRelation(withStoreAttribution(ctx), m, lc)
	return err
}

// rowToCreate is the row a create of e with opts stores, with its template
// defaults and computed values and before any hook or automation. The relation rules judge it as
// the source of an edge, so a default cannot get past them. A handle that is
// not field-gated judges nothing and gets nil.
func rowToCreate(
	ctx context.Context, m *Manager, e *entity.Entity, opts entity.CreateOptions,
) (*entity.Entity, error) {
	if !fieldGated(m) {
		return nil, nil //nolint:nilnil // no rule is asked, so no row is needed
	}
	return newRow(ctx, m, e, opts)
}

// newRow is the row a create of e with opts stores before its triggers run:
// the template, the caller's values over it, and the computed values. The
// `relations:` rules judge a new source row by it.
func newRow(ctx context.Context, m *Manager, e *entity.Entity, opts entity.CreateOptions) (*entity.Entity, error) {
	def, ok := m.deps.Meta.GetEntityDef(e.Type)
	if !ok {
		return nil, fmt.Errorf("unknown entity type: %s", e.Type)
	}
	row := entity.New(opts.ID, e.Type)
	if err := proposeCreate(ctx, m.deps, def, row, createCoreOpts{
		Face: opts.Face, TemplateVariant: opts.Variant, Properties: e.Properties, Content: e.Content,
	}); err != nil {
		return nil, err
	}
	canonicalizeStoredProps(m.deps.Meta, row.Type, row.Properties)
	return row, m.deps.Computed.Evaluate(ctx, row)
}

// checkLinkedRelation checks the cardinality bound and the ownership rules
// of the edge key names, before the new entity is written. The new end is
// blank in key: it has no edges yet, so only the existing end is counted.
// The relation write checks again with both ids, as every relation create
// does.
func checkLinkedRelation(ctx context.Context, view store.Store, m *Manager, key entity.RelationKey) error {
	if err := checkRelationCapacity(ctx, view, m.deps.Meta, key, nil, nil); err != nil {
		return err
	}
	return checkOwningEdgeLeaving(ctx, m.deps.Meta, view, key, nil)
}

// CheckCreate answers the create ACL question [Manager.CreateEntity] asks
// for an entity of typ at face, as the caller on ctx, without writing or
// auditing: an affordance probe. It reads no store; a refusal is the
// *[acl.ForbiddenError] the create would return, and a face the type
// does not admit is the face error.
//
// A package function rather than a Manager method: Manager is at its
// method cap.
func CheckCreate(ctx context.Context, m *Manager, typ string, face entity.Face) error {
	if err := m.deps.requireCreateFaceFor(typ, face); err != nil {
		return err
	}
	return m.authorizeAndAudit(withAffordanceProbe(ctx), acl.WriteRequest{
		Op: acl.OpCreate, Subject: acl.NewEntitySubject(typ, "", face),
	})
}

// CheckUpdateFields asks the field-write question [Manager.PatchEntity]
// asks for set on the stored row, as the caller on ctx, without writing. A
// nil value skips the enum-option check, for a value the caller learns only
// later; the write checks it again. Like [Manager.AuthorizeUpdate], it
// records a refusal as a denied write. Through a manager that is not field
// gated (see [FieldGated]) it allows every property, as the write does.
func CheckUpdateFields(ctx context.Context, m *Manager, row *entity.Entity, set map[string]any) error {
	if row == nil {
		return errors.New("entitymanager: CheckUpdateFields: nil row")
	}
	if !fieldGated(m) {
		return nil
	}
	return checkFieldWrite(ctx, m, row, set, nil)
}

// CheckRelate answers the relation-create ACL question [CreateLinked]
// asks for a relType edge from a new entity of fromType at fromFace, as
// the caller on ctx, without writing or auditing: an affordance probe
// like [CheckCreate]. It reads no store, so it names no stored row and
// needs no read gate; a refusal is the *[acl.ForbiddenError] the write
// would return. It does not ask the `relations:` rules: their `when:` reads
// values the caller may not have yet. The write asks them.
func CheckRelate(ctx context.Context, m *Manager, relType, fromType string, fromFace entity.Face) error {
	return m.authorizeAndAudit(withAffordanceProbe(ctx),
		RelationCreateRequest(m.deps.Meta, relType, fromType, "", relationTail(m, relType, fromFace)))
}

// beforeWriteError is a [CreateLinked] failure after which nothing was
// written: a refused check before the transaction, or a refused entity
// write inside it; see [WroteNothing].
type beforeWriteError struct{ err error }

func (e beforeWriteError) Error() string { return e.err.Error() }
func (e beforeWriteError) Unwrap() error { return e.err }

// WroteNothing reports whether err is a [CreateLinked] failure after which
// nothing was written: a refused check of the entity or the edge, or a
// refused entity write such as a validation failure, an illegal
// state-machine entry or an existing id. An error it does not recognize
// may still have written nothing.
func WroteNothing(err error) bool {
	_, ok := errors.AsType[beforeWriteError](err)
	return ok
}

// isEntityStoreWriteError reports whether err is a [createCore] failure of
// the store write itself, rather than a refusal. Whether such a write left
// anything behind is unknown.
func isEntityStoreWriteError(err error) bool {
	_, ok := errors.AsType[entityStoreWriteError](err)
	return ok
}

// writeLinkedRelation writes rel on view, reporting a duplicate the way
// [Manager.CreateRelation] does.
func writeLinkedRelation(
	ctx context.Context, view store.Store, m *Manager, key entity.RelationKey, rel *entity.Relation,
) error {
	err := writeRelationCreate(ctx, view, m.deps.Meta, key, rel, nil)
	if errors.Is(err, store.ErrConflict) {
		return fmt.Errorf("%w: %s --%s--> %s", ErrRelationAlreadyExists,
			entity.FormatStateRef(key.From, key.FromFace), key.Type, key.To)
	}
	return err
}

// relationTail is the tail an edge of relType from an entity at face
// leaves: the face for a content-scoped relation, none for an identity
// one or an unknown type.
func relationTail(m *Manager, relType string, face entity.Face) entity.Face {
	def, ok := m.deps.Meta.GetRelationDef(relType)
	if !ok || def.Scope.IsIdentity() {
		return ""
	}
	return face
}
