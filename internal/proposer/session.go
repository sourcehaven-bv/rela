package proposer

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// ErrNoSession reports a write in proposal mode where no changeset is open for
// its caller: the surface it came in through does not take proposals.
var ErrNoSession = errors.New("this client is in proposal mode, and changes cannot be proposed here")

// Session is one changeset being filled by one principal. It is safe for
// concurrent use; the ops of one session are planned one after the other.
type Session struct {
	// These are fixed. Of a buffered session the ops stay in memory until
	// [Writer.Finish].
	buffered bool
	id       string
	source   string
	proposer proposals.Proposer

	mu sync.Mutex
	cs proposals.Changeset
	// stored reports that the store has the changeset.
	stored   bool
	finished bool
	ops      []plannedOp
}

// plannedOp is an undecided op of the changeset, in the form a later op is
// planned against.
type plannedOp struct {
	entitymanager.ChangeOp

	// derived names the values that were computed from stored rows, which the
	// proposer may not be able to read.
	derived []string
	// ask is the write as the caller gave it, for the row that was planned.
	// Only the session that planned the op has it.
	ask request
}

func newSession(cs proposals.Changeset) *Session {
	return &Session{id: cs.ID, source: cs.Source, proposer: cs.Proposer, cs: cs}
}

// Stored reports whether the store holds the changeset. That can be so without
// a receipt, when a change failed and could not be taken back.
func (s *Session) Stored() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stored
}

// Changeset returns the id of the changeset. It is fixed from the start, also
// before the first op is stored.
func (s *Session) Changeset() string { return s.id }

// Receipt says what one call proposed.
type Receipt struct {
	Changeset string
	// Op is the number of the change within the changeset.
	Op   int
	Kind string
	// Type is the entity type, and for a relation the relation type.
	Type string
	// Target is the address of the entity, or both ends of the relation.
	Target   string
	Warnings []entity.Warning
}

// Call collects the receipts of the writes made with one ctx. A call without a
// receipt proposed nothing, whatever it returned.
type Call struct {
	session *Session

	mu       sync.Mutex
	receipts []Receipt
}

// Receipts returns the receipts so far, in order.
func (c *Call) Receipts() []Receipt {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.receipts)
}

func (c *Call) add(r Receipt) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.receipts = append(c.receipts, r)
}

// callKey is the context key of the current [Call].
type callKey struct{}

// WithSession returns a ctx whose proposed writes go to s, and the [Call] that
// collects their receipts.
func WithSession(ctx context.Context, s *Session) (context.Context, *Call) {
	c := &Call{session: s}
	return context.WithValue(ctx, callKey{}, c), c
}

// callOn returns the [Call] on ctx and the identity it proposes under. It
// refuses a session that another principal opened.
func callOn(ctx context.Context) (*Call, proposals.Proposer, error) {
	c, _ := ctx.Value(callKey{}).(*Call)
	if c == nil || c.session == nil {
		return nil, proposals.Proposer{}, ErrNoSession
	}
	p, err := c.session.ownerOn(ctx)
	return c, p, err
}

// ownerOn returns the proposer of s when that is the principal on ctx.
func (s *Session) ownerOn(ctx context.Context) (proposals.Proposer, error) {
	p, err := proposerOn(ctx, s.source)
	if err != nil {
		return proposals.Proposer{}, err
	}
	if p.Identity != s.proposer.Identity {
		return proposals.Proposer{}, ErrNoSession
	}
	return p, nil
}

// Refresh gives s what from holds, a later read of the same changeset. An
// erasure does not raise the revision, so without this a session that is kept
// would go on with an op that has no content any more.
func (s *Session) Refresh(from *Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if from.id != s.id || from.cs.Revision < s.cs.Revision {
		return nil
	}
	return s.adopt(from.cs)
}

// adopt makes cs the state of s. The ops come from cs, because someone else can
// have renamed or erased what they name. Only which values were derived is not
// stored, so that stays as s knows it. An op that builds on a create that cannot
// be accepted any more goes with that create.
func (s *Session) adopt(cs proposals.Changeset) error {
	ops := make([]plannedOp, 0, len(cs.Ops))
	out := map[int]bool{}
	for _, op := range cs.Ops {
		rel := cmp.Or(op.Relation, &proposals.Relation{})
		if op.State != proposals.OpPending || op.Erased ||
			out[op.Origin] || out[rel.FromOrigin] || out[rel.ToOrigin] {

			out[op.Seq] = true
			continue
		}
		decoded, err := decodeOp(op)
		if err != nil {
			return err
		}
		next := plannedOp{ChangeOp: decoded, derived: rowsValues(decoded.Values)}
		if i := slices.IndexFunc(s.ops, func(have plannedOp) bool { return have.Seq == op.Seq }); i >= 0 {
			next.derived = s.ops[i].derived
		}
		ops = append(ops, next)
	}
	s.cs, s.ops = cs, ops
	return nil
}

// rowsValues names the values that are a list of rows. Whether a stored op
// computed one from stored rows is not recorded, so all of them count.
func rowsValues(values map[string]any) []string {
	var out []string
	for name, v := range values {
		list, _ := v.([]any)
		if slices.ContainsFunc(list, func(item any) bool { _, row := item.(map[string]any); return row }) {
			out = append(out, name)
		}
	}
	return out
}

// shape is op as [proposals.Ends] looks at it, without the content.
func (op plannedOp) shape() proposals.Op {
	out := proposals.Op{
		Seq: op.Seq, Kind: proposals.OpKind(op.Kind), Target: op.Ref, AddsFace: op.AddsFace, Origin: op.Origin,
		State: proposals.OpPending,
	}
	if key := op.Relation; key != (entity.RelationKey{}) {
		from := entity.Ref{ID: key.From, Face: key.FromFace}
		out.Relation = &proposals.Relation{
			From: from, Type: key.Type, To: key.To, FromOrigin: op.Origin, ToOrigin: op.ToOrigin,
		}
		out.Origin = 0
	}
	return out
}

// Created returns the rows of entity id that the changeset creates, one per
// face, with the later changes applied. They hold only what the proposer gave:
// no defaults and no computed values. Rows that add a face to a stored entity
// are in [Session.CreatedFaces].
func (s *Session) Created(id string) []*entity.Entity {
	entities, _ := s.created(id)
	return entities
}

// CreatedFaces is [Session.Created] for the rows that add a face to an entity
// that was stored. Nobody who cannot read that entity now may see them: they
// would tell whether it was hidden or deleted.
func (s *Session) CreatedFaces(id string) []*entity.Entity {
	_, faces := s.created(id)
	return faces
}

func (s *Session) created(id string) (entities, faces []*entity.Entity) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bySeq := map[int]*entity.Entity{}
	for _, op := range s.ops {
		switch {
		case op.Ref.ID != id:
		case op.Kind == entitymanager.ChangeCreate:
			row := supplied(op.ChangeOp, nil)
			bySeq[op.Seq] = row
			if op.AddsFace {
				faces = append(faces, row)
			} else {
				entities = append(entities, row)
			}
		case op.Kind == entitymanager.ChangePatch && bySeq[op.Origin] != nil:
			op.applyTo(bySeq[op.Origin], op.Values)
		}
	}
	return entities, faces
}

// Overlay returns row with the changes that the changeset makes to it. row is
// as its reader may see it, and nothing that was withheld from the reader is
// added: a redacted property stays redacted, and a value computed from stored
// rows shows only where row already has the property. row itself is not
// changed.
//
// Nil: accepted, and returns nil.
func (s *Session) Overlay(row *entity.Entity) *entity.Entity {
	if row == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := row.Clone()
	for _, op := range s.ops {
		if op.Kind != entitymanager.ChangePatch || op.Ref != row.Ref() {
			continue
		}
		shown := map[string]any{}
		for name, v := range op.Values {
			_, had := row.Properties[name]
			if !row.IsRedacted(name) && (had || !slices.Contains(op.derived, name)) {
				shown[name] = v
			}
		}
		op.applyTo(out, shown)
	}
	return out
}

func (op plannedOp) applyTo(e *entity.Entity, values map[string]any) {
	for name, v := range values {
		e.Properties[name] = entity.CloneValue(v)
	}
	for _, name := range op.Unset {
		delete(e.Properties, name)
	}
	if op.Content != nil {
		e.Content = *op.Content
	}
}
