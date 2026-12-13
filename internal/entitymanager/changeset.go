package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// Changesets hold writes that an automated writer proposes and a person
// decides on (DEC-IVGE7QW). This package plans one op of a changeset: it runs
// the checks an ordinary write by the same principal runs, and writes nothing.
// The changeset store and the review are elsewhere.

// ChangeKind names the write a [ChangeOp] stands for.
type ChangeKind string

// The kinds of write a changeset holds.
const (
	ChangeCreate   ChangeKind = "create"
	ChangePatch    ChangeKind = "patch"
	ChangeDelete   ChangeKind = "delete"
	ChangeRelate   ChangeKind = "relate"
	ChangeUnrelate ChangeKind = "unrelate"
)

// ChangeOp is one write of a changeset, with decoded values.
type ChangeOp struct {
	// Seq numbers the op within its changeset. [Changesets.Plan] reads it on
	// earlier ops only.
	Seq  int
	Kind ChangeKind
	// Type is the entity type. A create names it; Plan fills it in for a
	// patch and a delete.
	Type string
	// Ref is the row a create, patch or delete acts on. A create of a type
	// with generated ids has no id yet. An implicit face deletes the whole
	// entity.
	Ref entity.Ref
	// Prefix and Variant are the id prefix and the template of a create.
	Prefix  string
	Variant string
	// Values are the properties to set, of the entity or of the relation.
	Values map[string]any
	// Rows are row ops of a patch. Plan resolves them into Values.
	Rows    map[string][]entity.RowOp
	Unset   []string
	Content *string
	// Relation is the edge of a relate or unrelate.
	Relation entity.RelationKey
}

// PlannedOp is an op that passed every check of its proposer.
type PlannedOp struct {
	// Op is the op to store: id and type filled in, values normalized.
	Op ChangeOp
	// Base holds the value each property of a patch has before the op, with
	// the earlier ops of the changeset applied. A property without a key was
	// not set. BaseContent is the body, when the op changes it.
	Base        map[string]any
	BaseContent *string
	// Needs are the seqs of the earlier creates that must be accepted before
	// this op can be.
	Needs []int
	// BaseVersion identifies the rows a delete removes. It is a hash of every
	// stored value, hidden ones included, so it must never leave the server:
	// whoever has it can test guesses.
	BaseVersion string
	Warnings    []entity.Warning
}

// PlanRefusedError reports an op that does not fit the earlier ops of its
// changeset. The message says what to do instead.
type PlanRefusedError struct{ Reason string }

func (e *PlanRefusedError) Error() string { return "cannot propose this change: " + e.Reason }

func refusePlan(format string, args ...any) error {
	return &PlanRefusedError{Reason: fmt.Sprintf(format, args...)}
}

// ReservedIDs answers which generated ids open proposals hold, so that
// neither a later proposal nor a live create takes one.
type ReservedIDs interface {
	// HighestReserved returns the highest number that an undecided proposed
	// create holds in the series of prefix, and 0 when there is none. It
	// matches ids as [entity.SequentialNumber] does.
	HighestReserved(ctx context.Context, prefix string) (int, error)
}

// Changesets plans changeset ops on top of a [Manager].
type Changesets struct {
	m     *Manager
	edges RowRefEdgeGate
}

// NewChangesets returns the planner of m. edges is the relation gate of the
// transport the proposal comes in through.
//
// Nil: rejected for both, and for a manager without [Deps.ReservedIDs].
func NewChangesets(m *Manager, edges RowRefEdgeGate) (*Changesets, error) {
	switch {
	case m == nil:
		return nil, errors.New("entitymanager: NewChangesets: manager is required")
	case edges == nil:
		return nil, errors.New("entitymanager: NewChangesets: edge gate is required")
	case m.deps.ReservedIDs == nil:
		return nil, errors.New("entitymanager: NewChangesets: the manager needs ReservedIDs")
	}
	return &Changesets{m: m, edges: edges}, nil
}

// planningHandle returns a copy of m that plans writes: it asks what the
// principal may propose rather than write, gates fields, records nothing and
// cannot write to the store.
func planningHandle(m *Manager) *Manager {
	deps := m.deps
	deps.Store = newPlanStore(m.deps.Store)
	deps.Audit = audit.Nop{}
	return &Manager{deps: deps, fieldGate: true, planning: true}
}

// siblings are the earlier ops of a changeset, as far as a later op builds on
// them.
type siblings struct {
	creates map[string]ChangeOp
	patches map[entity.Ref][]ChangeOp
	deletes []entity.Ref
	edges   map[entity.RelationKey]bool
}

func newSiblings(earlier []ChangeOp) siblings {
	s := siblings{
		creates: map[string]ChangeOp{},
		patches: map[entity.Ref][]ChangeOp{},
		edges:   map[entity.RelationKey]bool{},
	}
	for _, op := range earlier {
		switch op.Kind {
		case ChangeCreate:
			s.creates[op.Ref.ID] = op
		case ChangePatch:
			s.patches[op.Ref] = append(s.patches[op.Ref], op)
		case ChangeDelete:
			s.deletes = append(s.deletes, op.Ref)
		case ChangeRelate, ChangeUnrelate:
			s.edges[op.Relation] = true
		}
	}
	return s
}

// gone reports whether an earlier op deletes entity id, or its given face.
func (s siblings) gone(id string, face entity.Face) bool {
	return slices.ContainsFunc(s.deletes, func(d entity.Ref) bool {
		return d.ID == id && (d.Face.IsImplicit() || d.Face == face)
	})
}

// mentions reports whether any earlier op acts on entity id or relates it.
func (s siblings) mentions(id string) bool {
	if _, ok := s.creates[id]; ok {
		return true
	}
	for ref := range s.patches {
		if ref.ID == id {
			return true
		}
	}
	for key := range s.edges {
		if key.From == id || key.To == id {
			return true
		}
	}
	return slices.ContainsFunc(s.deletes, func(d entity.Ref) bool { return d.ID == id })
}

// highest is the highest number an earlier create holds in the series of
// prefix.
func (s siblings) highest(prefix string) int {
	top := 0
	for id := range s.creates {
		if n, ok := entity.SequentialNumber(id, prefix); ok {
			top = max(top, n)
		}
	}
	return top
}

// withSiblings is a [ReservedIDs] that also counts the creates of one
// changeset.
type withSiblings struct {
	ReservedIDs

	sib siblings
}

func (w withSiblings) HighestReserved(ctx context.Context, prefix string) (int, error) {
	n, err := w.ReservedIDs.HighestReserved(ctx, prefix)
	return max(n, w.sib.highest(prefix)), err
}

// foldPatches merges ops on one row into the patch that has their combined
// effect. A later op wins.
func foldPatches(ops ...ChangeOp) entity.Patch {
	var out entity.Patch
	for _, op := range ops {
		for name, v := range op.Values {
			if out.Properties == nil {
				out.Properties = map[string]any{}
			}
			out.Properties[name] = v
			out.MetaUnset = slices.DeleteFunc(out.MetaUnset, func(n string) bool { return n == name })
		}
		for _, name := range op.Unset {
			delete(out.Properties, name)
			if !slices.Contains(out.MetaUnset, name) {
				out.MetaUnset = append(out.MetaUnset, name)
			}
		}
		if op.Content != nil {
			out.Content = op.Content
		}
	}
	return out
}

// pickValues returns the values from holds for names; a name it lacks is
// left out.
func pickValues(from map[string]any, names ...string) map[string]any {
	out := make(map[string]any, len(names))
	for _, name := range names {
		if v, ok := from[name]; ok {
			out[name] = v
		}
	}
	return out
}

// touched returns the properties op sets or removes.
func (op ChangeOp) touched() []string {
	names := slices.Concat(slices.Collect(maps.Keys(op.Values)), slices.Collect(maps.Keys(op.Rows)), op.Unset)
	slices.Sort(names)
	return slices.Compact(names)
}
