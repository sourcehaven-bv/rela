package proposer

import (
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

// adopt makes cs the state of s. The ops come from cs, because someone else can
// have renamed or removed what they name. Only which values were derived is not
// stored, so that stays as s knows it.
func (s *Session) adopt(cs proposals.Changeset) error {
	ops := make([]plannedOp, 0, len(cs.Ops))
	for _, op := range cs.Ops {
		if op.State != proposals.OpPending {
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

// earlier returns the ops that the next one is planned against.
func (s *Session) earlier() []entitymanager.ChangeOp { return changeOps(s.ops) }

func changeOps(ops []plannedOp) []entitymanager.ChangeOp {
	out := make([]entitymanager.ChangeOp, len(ops))
	for i, op := range ops {
		out[i] = op.ChangeOp
	}
	return out
}

// Created returns the rows of entity id that the changeset creates, one per
// face, with the later changes applied. They hold only what the proposer gave:
// no defaults and no computed values. A stored entity can have other faces, so
// a caller that resolves a bare id looks at both.
func (s *Session) Created(id string) []*entity.Entity {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*entity.Entity
	for _, op := range s.ops {
		switch {
		case op.Ref.ID != id:
		case op.Kind == entitymanager.ChangeCreate:
			out = append(out, supplied(op.ChangeOp, nil))
		case op.Kind == entitymanager.ChangePatch:
			i := slices.IndexFunc(out, func(e *entity.Entity) bool { return e.Ref() == op.Ref })
			if i >= 0 {
				op.applyTo(out[i], op.Values)
			}
		}
	}
	return out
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
