// Package proposer turns the writes of a caller in proposal mode into a
// changeset that a person reviews (DEC-IVGE7QW).
//
// [Writer] has the methods of the ordinary entity writer. Each call is checked
// as a write by the same principal and recorded as one op. Nothing reaches the
// graph. [Switch] picks between the live writer and the proposing one per call.
//
// # Sessions
//
// A [Session] holds the changeset that calls add to. It travels on ctx, see
// [WithSession], and belongs to one principal. A stored session
// ([Writer.OpenChangeset]) stores each op at once. A buffered session
// ([Writer.OpenRun]) keeps the ops in memory until [Writer.Finish], so a
// script that fails leaves nothing behind.
//
// # What the caller may learn
//
// An error, a result and a receipt hold what the caller itself supplied, and
// the ids that rela chose. They never hold a stored value. A changeset of
// someone else, an expired one and a missing one give the same error.
//
// # Content that is erased meanwhile
//
// A proposal copies the stored values it changes, as the base that a reviewer
// compares with. A hard delete or a purge of an entity must remove the copies that
// are stored, with EraseEntity of the proposal store. A hook of the entity manager
// does that, and [proposals.Sweeper] finds what it misses.
//
// It cannot remove the copies still in memory. So [Writer.Finish] plans the ops
// of a run again right before it stores them, and every op is planned once more
// after it is stored. When a row is gone the op is refused. When the row holds
// something else the op is taken out, and stored again with the new base. An
// erasure that comes later finds it. A run is stored at most three times. When
// rows still change by then, it fails and nothing stays stored.
//
// This is about the bases. A proposed value is what the caller gave, and a
// script can have copied text into it that it read before the erasure.
//
// # An entity that the proposer cannot read any more
//
// Such an entity is hidden, or it is gone. The answers of this package are the
// same for both, and for one that got another id: the status and the expiry of the
// changeset do not change; [Writer.Describe] names neither; and a later op is
// planned without the ops on that entity, see [proposals.End].
//
// Four things are not covered. Time is one. An ordinary write tells some things
// as well, such as that an id or a unique value is taken, and so does a proposal.
// A new id of another length changes the size that counts for the limits. And an
// op that a reviewer accepted shows that its entity existed when the review of it
// began.
package proposer

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

const (
	// runLifetime covers the moment between storing and submitting the ops of
	// a buffered session. What a crash leaves there expires soon.
	runLifetime = time.Hour
	// maxAttempts is how often one op, or one run, is stored when others write
	// too.
	maxAttempts = 3
	// undoTimeout and finishTimeout bound the store work that goes on after
	// the caller's ctx is done.
	undoTimeout   = 10 * time.Second
	finishTimeout = 2 * time.Minute
)

// Planner checks one op as a write by the principal on ctx, and says which of
// refs that principal can read. [entitymanager.Changesets] implements it.
type Planner interface {
	Readable(ctx context.Context, refs []entity.Ref) (map[entity.Ref]bool, error)
	Plan(
		ctx context.Context, earlier []entitymanager.ChangeOp, op entitymanager.ChangeOp,
	) (entitymanager.PlannedOp, error)
}

// Store is what the proposer uses of [proposals.Store]. It has none of the
// reviewer's methods.
type Store interface {
	Create(ctx context.Context, cs proposals.Changeset, now time.Time) (proposals.Changeset, error)
	Usage(ctx context.Context, p proposals.Proposer, source string, now time.Time) (proposals.Usage, error)
	Append(
		ctx context.Context, id string, p proposals.Proposer, source string, revision int64, ops []proposals.Op,
		now time.Time,
	) (proposals.Changeset, error)
	RemoveLast(
		ctx context.Context, id string, p proposals.Proposer, source string, revision int64, seq int, now time.Time,
	) (proposals.Changeset, error)
	Discard(ctx context.Context, id string, p proposals.Proposer, source string, now time.Time) error
	Get(ctx context.Context, id string, now time.Time) (proposals.Changeset, error)
	List(ctx context.Context, f proposals.Filter, pg proposals.Page, now time.Time) ([]proposals.Summary, string, error)
	Transition(
		ctx context.Context, id string, p proposals.Proposer, from []proposals.Status, to proposals.Status,
		expires, now time.Time,
	) (proposals.Changeset, error)
}

// IDs answers whether an entity has the id, whoever may read that entity. The
// entity store implements it. The proposer asks it only about an id that rela
// chose itself.
type IDs interface {
	IDTakenFolded(ctx context.Context, id, except string) (bool, error)
}

// AuditSink records refused proposals.
type AuditSink interface {
	Record(rec audit.Record)
}

// Clock tells the writer the time.
type Clock interface {
	Now() time.Time
}

// SystemClock is the wall clock.
type SystemClock struct{}

// Now returns the current time.
func (SystemClock) Now() time.Time { return time.Now() }

// Deps are the collaborators of a [Writer]. Every field is required.
type Deps struct {
	Planner Planner
	Store   Store
	IDs     IDs
	Audit   AuditSink
	// Limiter bounds how fast one proposer may ask. All writers of a process
	// share one, so a config reload does not reset it.
	Limiter *Limiter
	Clock   Clock
	// Lifetimes says how long a changeset stays open and how long a submitted
	// one waits for review. It is asked once per operation, so a reload of
	// the schema applies to the next one.
	Lifetimes Lifetimes
}

// Lifetimes returns the open and the submitted lifetime of a changeset.
type Lifetimes func() (open, submitted time.Duration)

// Writer records writes as ops of the changeset of the [Session] on ctx. What
// a changeset cannot carry is refused, never left out. It is safe for
// concurrent use.
type Writer struct{ deps Deps }

// New returns a Writer.
//
// Nil: rejected for every field of deps.
func New(deps Deps) (*Writer, error) {
	switch {
	case deps.Planner == nil:
		return nil, errors.New("proposer: New: Planner is required")
	case deps.Store == nil:
		return nil, errors.New("proposer: New: Store is required")
	case deps.IDs == nil:
		return nil, errors.New("proposer: New: IDs is required")
	case deps.Audit == nil:
		return nil, errors.New("proposer: New: Audit is required")
	case deps.Limiter == nil:
		return nil, errors.New("proposer: New: Limiter is required")
	case deps.Clock == nil:
		return nil, errors.New("proposer: New: Clock is required")
	case deps.Lifetimes == nil:
		return nil, errors.New("proposer: New: Lifetimes is required")
	}
	return &Writer{deps: deps}, nil
}

// CreateEntity proposes a new entity. The result holds the id it will get and
// the values the caller gave; defaults and automations follow when a person
// accepts the proposal.
//
// [entity.CreateOptions.WriteExternalRefs] is a permission and not a request,
// so it is ignored: a proposal never sets an external reference.
func (w *Writer) CreateEntity(
	ctx context.Context, e *entity.Entity, opts entity.CreateOptions,
) (*entity.CreateResult, error) {
	if e == nil {
		return nil, errors.New("proposer: CreateEntity: entity is required")
	}
	ask := request{op: entitymanager.ChangeOp{
		Kind: entitymanager.ChangeCreate, Type: e.Type, Ref: entity.Ref{ID: opts.ID, Face: opts.Face},
		Values: e.Properties,
	}}
	if e.Content != "" {
		ask.op.Content = &e.Content
	}
	switch {
	case opts.Prefix != "":
		ask.unsupported = "a proposal cannot choose an id prefix; leave the prefix out"
	case opts.Variant != "":
		ask.unsupported = "a proposal cannot use a template variant; leave the variant out and set the values yourself"
	case opts.SkipAutomation:
		ask.unsupported = "a proposal cannot skip automations"
	}
	done, err := w.propose(ctx, ask)
	if err != nil {
		return nil, err
	}
	return &entity.CreateResult{Entity: supplied(done.op, nil), Warnings: done.warnings}, nil
}

// PatchEntity proposes a change of the named properties or the body of id,
// which is `ID` or `ID@face`. The result holds only what the caller gave.
// About [entity.Patch.WriteExternalRefs] see [Writer.CreateEntity].
func (w *Writer) PatchEntity(ctx context.Context, id string, p entity.Patch) (*entity.UpdateResult, error) {
	ref, parseErr := entity.ParseRef(id)
	ask := request{op: entitymanager.ChangeOp{
		Kind: entitymanager.ChangePatch, Ref: ref, Values: without(p.Properties, p.MetaUnset),
		Unset: p.MetaUnset, Content: p.Content, Rows: keyedInserts(p.Rows),
	}}
	switch {
	case parseErr != nil:
		ask.unsupported = "this is not a valid entity address; use the id, or id@face"
	case p.ExpectedVersion != "":
		ask.unsupported = expectationUnsupported
	case p.IsEmpty():
		ask.unsupported = "this update changes nothing; name a property or the body"
	}
	done, err := w.propose(ctx, ask)
	if err != nil {
		return nil, err
	}
	return &entity.UpdateResult{Entity: supplied(done.op, p.Rows), Warnings: done.warnings}, nil
}

// UpdateEntity refuses: a whole entity holds values the caller did not mean to
// change, and a reviewer could not tell which.
func (w *Writer) UpdateEntity(ctx context.Context, e *entity.Entity) (*entity.UpdateResult, error) {
	if e == nil {
		return nil, errors.New("proposer: UpdateEntity: entity is required")
	}
	_, err := w.propose(ctx, request{
		op:          entitymanager.ChangeOp{Kind: entitymanager.ChangePatch, Type: e.Type, Ref: e.Ref()},
		unsupported: "a proposal cannot replace a whole entity; update only the properties that change",
	})
	return nil, err
}

// DeleteEntity proposes to delete id. Without cascade it refuses an entity
// that has relations, as an ordinary delete does.
func (w *Writer) DeleteEntity(ctx context.Context, id string, cascade bool) (*entity.DeleteResult, error) {
	return w.DeleteEntityFace(ctx, id, entity.ImplicitFace, cascade)
}

// DeleteEntityFace proposes to delete one face of id.
func (w *Writer) DeleteEntityFace(
	ctx context.Context, id string, face entity.Face, cascade bool,
) (*entity.DeleteResult, error) {
	done, err := w.propose(ctx, request{
		op:        entitymanager.ChangeOp{Kind: entitymanager.ChangeDelete, Ref: entity.Ref{ID: id, Face: face}},
		noCascade: !cascade,
	})
	if err != nil {
		return nil, err
	}
	return &entity.DeleteResult{DeletedEntities: []*entity.Entity{supplied(done.op, nil)}}, nil
}

// RenameEntity refuses: other proposals and links name the id.
func (w *Writer) RenameEntity(
	ctx context.Context, oldID, _ string, _ entity.RenameOptions,
) (*entity.RenameResult, error) {
	_, err := w.propose(ctx, request{
		op: entitymanager.ChangeOp{
			Kind: changeRename, Ref: entity.Ref{ID: oldID, Face: entity.ImplicitFace},
		},
		unsupported: "a rename cannot be proposed; ask a person to rename it",
	})
	return nil, err
}

// CreateRelation proposes a relation with its values and body. The result
// holds only what the caller gave.
func (w *Writer) CreateRelation(
	ctx context.Context, key entity.RelationKey, opts entity.RelationOptions,
) (*entity.Relation, error) {
	ask := request{op: entitymanager.ChangeOp{
		Kind: entitymanager.ChangeRelate, Relation: key, Values: opts.Properties, Content: opts.Content,
	}}
	switch {
	case opts.ExpectedVersion != "":
		ask.unsupported = expectationUnsupported
	case opts.Position != nil:
		ask.unsupported = "a proposal cannot choose a place in an ordered list; leave the position out"
	case len(opts.MetaUnset) > 0:
		ask.unsupported = "a proposal cannot remove properties of a relation"
	}
	done, err := w.propose(ctx, ask)
	if err != nil {
		return nil, err
	}
	rel := &entity.Relation{
		From: key.From, FromFace: key.FromFace, Type: key.Type, To: key.To, Properties: cloneValues(done.op.Values),
	}
	if done.op.Content != nil {
		rel.Content = *done.op.Content
	}
	return rel, nil
}

// DeleteRelation proposes to remove a relation.
func (w *Writer) DeleteRelation(ctx context.Context, key entity.RelationKey) error {
	_, err := w.propose(ctx, request{op: entitymanager.ChangeOp{Kind: entitymanager.ChangeUnrelate, Relation: key}})
	return err
}

// supplied returns the entity that op names, with only what the caller gave.
// The value of a property in rows is left out: it has stored rows in it.
func supplied(op entitymanager.ChangeOp, rows map[string][]entity.RowOp) *entity.Entity {
	e := &entity.Entity{ID: op.Ref.ID, Type: op.Type, Face: op.Ref.Face, Properties: cloneValues(op.Values)}
	for name := range rows {
		delete(e.Properties, name)
	}
	if op.Content != nil {
		e.Content = *op.Content
	}
	return e
}

// keyedInserts returns rows with a key for each new row, so that a row keeps
// its key when the op is planned again. A later op can name it.
func keyedInserts(rows map[string][]entity.RowOp) map[string][]entity.RowOp {
	out := make(map[string][]entity.RowOp, len(rows))
	for name, ops := range rows {
		ops = slices.Clone(ops)
		for i := range ops {
			ops[i].Values = maps.Clone(ops[i].Values)
			if ops[i].Op == entity.RowInsert && ops[i].Key == "" {
				ops[i].Key = entitymanager.NewRowKey()
			}
		}
		out[name] = ops
	}
	return out
}

func cloneValues(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for name, v := range in {
		out[name] = entity.CloneValue(v)
	}
	return out
}

// without returns values less the names in unset. In one patch a removal wins
// from a value, see [entity.Patch].
func without(values map[string]any, unset []string) map[string]any {
	out := cloneValues(values)
	for _, name := range unset {
		delete(out, name)
	}
	return out
}
