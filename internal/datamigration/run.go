package datamigration

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/computed"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/schema"
	"github.com/Sourcehaven-BV/rela/internal/state"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// migrationTool is the attribution tool name stamped on every write a
// migration run makes (store.WithAttribution → last_edited_by_tool).
const migrationTool = "data-migration"

// updateBatchSize bounds how many entity updates share one store.Tx. One
// giant transaction over the whole graph is forbidden (on pg it stalls every
// writer for the duration); per-entity transactions waste round-trips.
const updateBatchSize = 200

// VersionCapture is the slice of the versioning service the runner needs for
// synchronous pre-delete capture (amendment A1) — nil on fs/mem builds,
// where git is the recovery path.
type VersionCapture interface {
	WriteVersion(ctx context.Context, in store.VersionInput) error
	WriteRelationVersion(ctx context.Context, in store.RelationVersionInput) error
}

// CommentThreads keeps comment threads at the address of the content they
// discuss when a migration moves or deletes rows (BUG-6OZBP9).
//
// Comments are keyed by entity address and stored outside the graph. On the
// entitymanager path they follow a delete through the AliasRewriter hook, but
// migration writes go straight to the store, below that hook, so the runner,
// the GC sweep and adopt-face must carry the upkeep themselves.
//
// Nil: accepted — the project has commenting disabled, so there are no
// threads to keep in step.
type CommentThreads interface {
	// FaceMoved moves a thread to the face its row was relocated to.
	FaceMoved(ctx context.Context, entityType, entityID string, from, to entity.Face) error
	// EntityDeleted drops every face's thread of a deleted entity.
	EntityDeleted(ctx context.Context, entityID string) error
}

// ProposalRefs keeps the open proposals at the address of the content they
// change when a migration moves or deletes rows (TKT-K5NDTA8). Like
// [CommentThreads] they live outside the graph, and a migration writes below
// the hook that they follow otherwise.
//
// It is called after the rows changed, and an error fails the run. Moved or
// erased first, the proposals of a row that then stays would be lost. A move is
// journaled in [Deps.State] before its batch commits, so a run that stops before
// the proposals followed leaves it for the next run and for the sweep over the
// proposals ([FollowJournaledMoves]).
//
// Nil: accepted: nothing can be proposed in this build.
type ProposalRefs interface {
	// FaceMoved moves the proposals on a row to the face it was relocated to.
	FaceMoved(ctx context.Context, entityType, entityID string, from, to entity.Face) error
	// EntityDeleted erases what the proposals hold of a deleted entity.
	EntityDeleted(ctx context.Context, entityID string) error
}

// Deps are the runner's collaborators. Store, Meta, State, Audit, ScriptFS
// and Lock are required; Versions (pg only), Comments and Proposals are optional.
type Deps struct {
	Store store.Store
	Meta  *metamodel.Metamodel
	// State is the drift ledger's home. It is NOT where migration state
	// lives — see MigState.
	State state.KV
	// MigState records which migrations have run and the shape the content
	// conforms to. Backend-selected (one implementation per storage tier) because
	// that record has to travel with the data it describes.
	MigState StateStore
	Audit    audit.Audit
	ScriptFS fs.FS // project root, for `lua:` step scripts
	Versions VersionCapture
	Comments CommentThreads
	// Proposals is set only in a build that can hold proposals.
	Proposals ProposalRefs
	// Lock serializes apply runs against every other migration/GC writer on
	// the same store (TKT-CPCBR7); build it with [LockFor]. Required even
	// though dry-runs never touch it: a destructive path must not lose its
	// serialization to a forgotten wiring line.
	Lock MigrationLock
	// ShowValues puts stored property values in notes and errors. Off by
	// default: run output lands in deploy logs (see hiddenValue).
	ShowValues bool
}

// Runner executes a resolved migration plan against one store.
type Runner struct {
	deps     Deps
	computed *computed.Set
	now      func() time.Time
}

// NewRunner validates required collaborators up front.
func NewRunner(deps Deps) (*Runner, error) {
	switch {
	case deps.Store == nil:
		return nil, errors.New("datamigration: NewRunner: Store is required")
	case deps.Meta == nil:
		return nil, errors.New("datamigration: NewRunner: Meta is required")
	case deps.State == nil:
		return nil, errors.New("datamigration: NewRunner: State is required")
	case deps.MigState == nil:
		return nil, errors.New("datamigration: NewRunner: MigState is required")
	case deps.Audit == nil:
		return nil, errors.New("datamigration: NewRunner: Audit is required")
	case deps.ScriptFS == nil:
		return nil, errors.New("datamigration: NewRunner: ScriptFS is required")
	case deps.Lock == nil:
		return nil, errors.New("datamigration: NewRunner: Lock is required (use LockFor)")
	}
	computedSet, err := computed.Compile(deps.Meta)
	if err != nil {
		return nil, fmt.Errorf("datamigration: NewRunner: compile computed properties: %w", err)
	}
	return &Runner{deps: deps, computed: computedSet, now: time.Now}, nil
}

// RunResult reports one Run invocation.
type RunResult struct {
	Applied bool // false = dry-run
	Files   []FileResult
	// ValidationBefore/After count entities failing property validation
	// against the LIVE metamodel before and after the run — the "will this
	// migration actually heal the data" signal. Only computed on apply and
	// dry-run alike (a read-only scan).
	ValidationBefore int
	ValidationAfter  int
}

// FileResult reports one migration file's execution.
type FileResult struct {
	Name  string
	Steps []StepResult
}

// Run executes the plan (from [Resolve]) in order. Dry-run (apply=false)
// counts affected records per step without writing. On apply, the migration
// record advances after EACH file completes — a crash between files resumes at
// the right position — and one audit record is emitted per applied file.
//
// The whole run executes under a system-attributed context: audit and
// version rows attribute to the invoking operator with the data-migration
// tool, never to a guessed identity.
func (r *Runner) Run(ctx context.Context, plan []*File, apply bool) (*RunResult, error) {
	if apply {
		// The whole apply run holds the migration lock: record advances and
		// bulk rewrites must not interleave with another runner, a GC apply,
		// or a gate adoption. Dry-runs are read-only and stay lock-free.
		release, err := r.deps.Lock.TryAcquire(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	p := principal.From(ctx)
	ctx = store.WithAttribution(ctx, store.Attribution{User: p.User, Tool: migrationTool})

	res := &RunResult{Applied: apply}
	// A read failure here would skew the before/after delta silently: the
	// count is a comparison, and an entity missing from only one side
	// moves the number for a reason that has nothing to do with the
	// migration. Fail rather than report a misleading delta (BUG-4KPN2M).
	before, beforeErr := schema.ValidateEntityProperties(ctx, r.deps.Store, r.deps.Meta)
	if beforeErr != nil {
		return nil, fmt.Errorf("datamigration: count property errors before migration: %w", beforeErr)
	}
	res.ValidationBefore = len(before)

	refs, err := newSideRefs(r.deps.Comments, r.deps.Proposals, r.deps.State)
	if err != nil {
		return nil, err
	}
	if apply {
		if err := refs.settle(ctx, r.deps.Store); err != nil {
			return nil, err
		}
	}
	for _, f := range plan {
		x := &Exec{
			Store:      r.deps.Store,
			Apply:      apply,
			ScriptFS:   r.deps.ScriptFS,
			Computed:   r.computed,
			ShowValues: r.deps.ShowValues,
			capture:    r.newCapturer(f.Name),
			refs:       refs,
		}
		fr := FileResult{Name: f.Name}
		for _, step := range f.Steps {
			sr, err := step.Run(ctx, x)
			fr.Steps = append(fr.Steps, sr)
			if err != nil {
				res.Files = append(res.Files, fr)
				return res, fmt.Errorf("datamigration: %s: step %s (%s): %w", f.Name, sr.Kind, sr.Target, err)
			}
		}
		res.Files = append(res.Files, fr)

		if apply {
			if err := r.advanceMarker(ctx, f); err != nil {
				return res, err
			}
			r.auditFile(ctx, p, f, fr)
		}
	}

	after, afterErr := schema.ValidateEntityProperties(ctx, r.deps.Store, r.deps.Meta)
	if afterErr != nil {
		return res, fmt.Errorf("datamigration: count property errors after migration: %w", afterErr)
	}
	res.ValidationAfter = len(after)
	return res, nil
}

// advanceMarker moves the record to the file's to-shape and appends the file
// to the applied list. Written only after every step of the file succeeded —
// the record must never claim conformance the data doesn't have.
func (r *Runner) advanceMarker(ctx context.Context, f *File) error {
	cur, err := r.deps.MigState.Load(ctx)
	if err != nil {
		return err
	}
	next, err := cur.WithApplied(f.Name, f.ToProjection, r.now().UTC())
	if err != nil {
		return err
	}
	return r.deps.MigState.Save(ctx, next)
}

// auditFile emits the per-file audit record: names, hashes and counts —
// never content (history-purge convention).
func (r *Runner) auditFile(ctx context.Context, p principal.Principal, f *File, fr FileResult) {
	total := 0
	for _, s := range fr.Steps {
		total += s.Affected
	}
	r.deps.Audit.Record(audit.Record{
		Time:       r.now().UTC(),
		Op:         audit.OpDataMigration,
		Principal:  p,
		AssertedBy: audit.AssertedByFrom(ctx),
		Summary: fmt.Sprintf("data migration %s applied: %d steps, %d records changed",
			f.Name, len(fr.Steps), total),
	})
}

// ---- execution context shared by steps ----

// sideRefs are the stores outside the graph that refer to rows by address.
type sideRefs struct {
	comments  CommentThreads
	proposals ProposalRefs
	// moves is where the moves wait for the proposals to follow. It is set
	// when proposals is.
	moves moveJournal
}

// newSideRefs returns the side stores of a run. kv holds the journal of moves.
//
// Nil: accepted for comments and proposals; kv is rejected with proposals.
func newSideRefs(comments CommentThreads, proposals ProposalRefs, kv state.KV) (sideRefs, error) {
	if proposals != nil && kv == nil {
		return sideRefs{}, errors.New("datamigration: the proposals need a state store for the move journal")
	}
	return sideRefs{comments: comments, proposals: proposals, moves: moveJournal{kv: kv}}, nil
}

// settle carries out the moves that an earlier run journaled and left.
func (r sideRefs) settle(ctx context.Context, st store.Store) error {
	if r.proposals == nil {
		return nil
	}
	return r.moves.settle(ctx, st, r.proposals)
}

// movesPlanned journals the moves of a batch before its transaction.
func (r sideRefs) movesPlanned(ctx context.Context, batch []faceMove) error {
	if r.proposals == nil {
		return nil
	}
	return r.moves.add(ctx, batch)
}

// rowsMoved moves the proposals along with a batch of rows whose move is
// committed, and then drops the batch from the journal. After an error the
// journal keeps it.
func (r sideRefs) rowsMoved(ctx context.Context, batch []faceMove) error {
	if r.proposals == nil {
		return nil
	}
	for _, m := range batch {
		if err := r.proposals.FaceMoved(ctx, m.e.Type, m.e.ID, m.e.Face, entity.Face(m.to)); err != nil {
			return fmt.Errorf("%s: the proposals did not follow the moved row; run again: %w", m.e.ID, err)
		}
	}
	return r.moves.remove(ctx, batch)
}

// batchFailed settles the journal after the transaction of batch failed. A backend
// without rollback can have moved some rows: their proposals follow. Then the
// batch leaves the journal, so a later row at the same address is not taken for
// this move. After an error the journal keeps the batch.
func (r sideRefs) batchFailed(ctx context.Context, st store.Store, batch []faceMove) error {
	if r.proposals == nil {
		return nil
	}
	var errs []error
	for _, m := range journaled(batch) {
		errs = append(errs, followMove(ctx, st, r.proposals, m))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return r.moves.remove(ctx, batch)
}

// entityDropped erases what the proposals hold of an entity that is deleted.
func (r sideRefs) entityDropped(ctx context.Context, id string) error {
	if r.proposals == nil {
		return nil
	}
	if err := r.proposals.EntityDeleted(ctx, id); err != nil {
		return fmt.Errorf("%s: the proposals still hold the deleted entity: %w", id, err)
	}
	return nil
}

// Exec is the per-file execution context handed to every step.
type Exec struct {
	Store    store.Store
	Apply    bool
	ScriptFS fs.FS
	Computed *computed.Set
	// ShowValues: see [Deps.ShowValues].
	ShowValues bool
	capture    *capturer
	refs       sideRefs

	// claimed holds, per entity type, the ids a filtered rename_entity_type
	// would move in a dry run. A later step of the same split leaves them
	// out, so its count is the one it would have on apply. Unused on apply,
	// where the moved ids simply no longer have the old type.
	claimed map[string]map[string]bool
}

// unclaimed returns ids without those claimed for typ.
func (x *Exec) unclaimed(typ string, ids []string) []string {
	return slices.DeleteFunc(ids, func(id string) bool { return x.claimed[typ][id] })
}

// claim records ids as taken from typ by a dry-run step.
func (x *Exec) claim(typ string, ids []string) {
	if x.claimed == nil {
		x.claimed = map[string]map[string]bool{}
	}
	if x.claimed[typ] == nil {
		x.claimed[typ] = map[string]bool{}
	}
	for _, id := range ids {
		x.claimed[typ][id] = true
	}
}

// forEachEntity runs fn over every entity of typ (collect-then-write, the
// normalize.go pattern: never mutate while iterating). Entities fn reports
// changed are written back in Tx batches; in dry-run they are only counted.
//
// # Every fn call finishes before the first write
//
// The lua step's graph reads (rela.get_entity, rela.get_relations) rely on
// this order. Because nothing of the step is stored until fn has seen every
// entity, every read inside the step sees the store as it was before the
// step, whatever order the rows come in. Writing as the loop goes would make
// one entity's answer depend on whether another was patched first.
// TestLuaReads_SeePreStepStateInEitherOrder pins it.
//
// # Every content state, not just the bare row
//
// The query selects AllFaces, so a step sees each FACE of an entity as its own
// row. Without it (the zero value means default-state rows only) a project
// using faces got half-migrated: `rename_property` would rewrite the bare row
// and leave every `@nl` row on the old name, silently (TKT-O0A8FO).
//
// This is the flag's documented purpose — "storage-inspection ... for
// infrastructure that must see rows exactly as they are stored" — and a
// migration is exactly that: it rewrites storage truth, and every row of a
// family conforms to the same schema. It is emphatically NOT world resolution,
// which is a read-path concern about choosing one face to show.
//
// Write-back stays correct because store.UpdateEntity is addressed by the
// entity's own Face: updating a face row leaves the bare row untouched and does
// not collapse the family.
func (x *Exec) forEachEntity(
	ctx context.Context, typ string, fn func(e *entity.Entity) (bool, error), res *StepResult,
) error {
	q := store.EntityQuery{Faces: store.AllFaces()}
	if typ != "*" {
		q.Type = typ
	}
	var changed []*entity.Entity
	for e, err := range x.Store.ListEntities(ctx, q) {
		if err != nil {
			return err
		}
		// A wildcard step leaves rela-managed records (flow runs) alone;
		// a step naming one is refused at parse time (refuseManagedTargets).
		if entity.IsManagedName(e.Type) {
			continue
		}
		did, err := fn(e)
		if err != nil {
			return fmt.Errorf("%s: %w", e.ID, err)
		}
		if did {
			changed = append(changed, e)
		}
	}
	res.Affected += len(changed)
	if !x.Apply {
		return nil
	}
	return x.writeBatches(ctx, changed)
}

// writeBatches writes changed back in Tx batches of updateBatchSize rows.
func (x *Exec) writeBatches(ctx context.Context, changed []*entity.Entity) error {
	for start := 0; start < len(changed); start += updateBatchSize {
		batch := changed[start:min(start+updateBatchSize, len(changed))]
		err := x.Store.Tx(ctx, func(s store.Store) error {
			txCtx := store.ContextInTx(ctx)
			for _, e := range batch {
				if err := s.UpdateEntity(txCtx, e); err != nil {
					return fmt.Errorf("%s: %w", e.ID, err)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// captureEntityDelete records a synchronous pre-delete version (A1); no-op
// without a versioning service. Unlike the entitymanager's best-effort hook,
// a FAILED capture here is a hard error: these deletes are bulk and (on the
// GC path) unattended, so "delete anyway" would destroy the only copy with
// no history row. The caller aborts; the operator retries once versioning is
// healthy — the steps are idempotent.
func (x *Exec) captureEntityDelete(ctx context.Context, e *entity.Entity) error {
	if x.capture == nil {
		return nil
	}
	return x.capture.entityDelete(ctx, e)
}

// captureRelationDelete records a synchronous pre-delete relation version;
// same hard-error contract as captureEntityDelete.
func (x *Exec) captureRelationDelete(ctx context.Context, rel *entity.Relation) error {
	if x.capture == nil {
		return nil
	}
	return x.capture.relationDelete(ctx, rel)
}

// dropThreads drops a deleted entity's comment threads; no-op without a
// comment service. Called before the delete, for the reason moveThreads
// gives, and again after it, for a comment posted while the row was still
// readable. A failure is a hard error for the reason captureEntityDelete
// gives: the step aborts and a re-run retries.
func (x *Exec) dropThreads(ctx context.Context, entityID string) error {
	if x.refs.comments == nil {
		return nil
	}
	if err := x.refs.comments.EntityDeleted(ctx, entityID); err != nil {
		return fmt.Errorf("%s: drop comment threads: %w", entityID, err)
	}
	return nil
}

// capturer performs the synchronous version captures, carrying the render
// projection (the projection schema_versions content-addresses — version
// rows always reference the RENDER schema, not the migration shape) and the
// attribution resolved once per file.
type capturer struct {
	w           VersionCapture
	schemaHash  string
	projection  []byte
	user, tool  string
	triggeredBy string
}

func (r *Runner) newCapturer(fileName string) *capturer {
	return newCapturer(r.deps.Versions, r.deps.Meta, migrationTool, fileName)
}

// newCapturer builds the synchronous version-capture sink, or nil when the
// backend has none (fs/memory, where git is the recovery path).
//
// Free function rather than a Runner method because the adopt-face command
// deletes zero-coordinate rows outside any migration file and needs the same
// pre-delete capture. tool and triggeredBy are parameters so an audit reader
// can tell a file-driven migration from a stranded-row repair.
func newCapturer(v VersionCapture, meta *metamodel.Metamodel, tool, triggeredBy string) *capturer {
	if v == nil {
		return nil
	}
	proj := metamodel.NewRenderProjection(meta)
	projJSON, err := proj.JSON()
	if err != nil {
		slog.Error("datamigration.capture_projection_marshal_failed", "error", err)
		return nil
	}
	return &capturer{
		w:           v,
		schemaHash:  proj.Hash(),
		projection:  projJSON,
		user:        principal.SystemUser(),
		tool:        tool,
		triggeredBy: triggeredBy,
	}
}

func (c *capturer) entityDelete(ctx context.Context, e *entity.Entity) error {
	err := c.w.WriteVersion(ctx, store.VersionInput{
		EntityID:      e.ID,
		Face:          e.Face,
		Op:            store.VersionOpDelete,
		Type:          e.Type,
		Content:       e.Content,
		Properties:    e.Properties,
		SchemaHash:    c.schemaHash,
		Projection:    c.projection,
		PrincipalUser: c.user,
		PrincipalTool: c.tool,
		TriggeredBy:   c.triggeredBy,
	})
	if err != nil {
		return fmt.Errorf("pre-delete version capture for %s: %w", e.ID, err)
	}
	return nil
}

func (c *capturer) relationDelete(ctx context.Context, rel *entity.Relation) error {
	err := c.w.WriteRelationVersion(ctx, store.RelationVersionInput{
		Key:           rel.Identity(),
		Op:            store.VersionOpDelete,
		Content:       rel.Content,
		Properties:    rel.Properties,
		SchemaHash:    c.schemaHash,
		Projection:    c.projection,
		PrincipalUser: c.user,
		PrincipalTool: c.tool,
		TriggeredBy:   c.triggeredBy,
	})
	if err != nil {
		return fmt.Errorf("pre-delete version capture for %s--%s--%s: %w", rel.From, rel.Type, rel.To, err)
	}
	return nil
}
