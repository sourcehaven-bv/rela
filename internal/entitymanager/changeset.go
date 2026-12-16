package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Changesets hold writes that an automated writer proposes and a person
// decides on (DEC-IVGE7QW). This package plans one op of a changeset: it runs
// the checks of an ordinary write by the same principal, except those only the
// apply makes, and writes nothing.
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
	// Generated reports that Plan chose the id of a create. Plan sets it
	// on a create, whatever the caller gives, and reads it nowhere else. Only a generated id is reserved: a
	// proposer must not be able to move the numbering of live creates.
	Generated bool
	// AddsFace reports that a create adds a content state to an entity that the
	// caller can read. Plan sets it as it sets Generated. It is false for an
	// entity that the caller cannot read, as for one that does not exist, so that
	// nothing that depends on it tells the two apart.
	AddsFace bool
	// Origin is the seq of the earlier create that makes the row of a patch or the
	// source of a relation, and ToOrigin that of its target. 0 is a stored one.
	// Plan sets them, whatever the caller gives.
	Origin   int
	ToOrigin int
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
	BaseVersion string `json:"-"`
	// TakesRelations reports that a delete removes the whole entity while it
	// has relations, hidden ones included. An ordinary write refuses such a
	// delete without cascade, with [ErrHasRelations], so the caller does too.
	TakesRelations bool
	Warnings       []entity.Warning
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
//
// A batch or linked create asks it inside its store transaction, where
// waiting for a second database connection can stall every writer. So each
// call gets the store view the id is generated on: inside a transaction that
// is the transaction's view, and an implementation on the store's pool
// queries on its connection.
type ReservedIDs interface {
	// HighestReserved returns the highest number that a generated id of an
	// undecided proposed create holds in the series of prefix, and 0 when there is none. It
	// matches ids as [entity.SequentialNumber] does. st is the view the id is
	// generated on.
	HighestReserved(ctx context.Context, st store.Store, prefix string) (int, error)
}

// Changesets plans changeset ops on top of a [Manager].
type Changesets struct {
	m *Manager
}

// NewChangesets returns the planner of m. It judges relations by the rules
// that a write of a [FieldGated] handle asks.
//
// Nil: rejected, and so is a manager without [Deps.ReservedIDs].
func NewChangesets(m *Manager) (*Changesets, error) {
	switch {
	case m == nil:
		return nil, errors.New("entitymanager: NewChangesets: manager is required")
	case m.deps.ReservedIDs == nil:
		return nil, errors.New("entitymanager: NewChangesets: the manager needs ReservedIDs")
	}
	return &Changesets{m: m}, nil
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
	creates []ChangeOp
	patches map[entity.Ref][]ChangeOp
	deletes []entity.Ref
	edges   map[entity.RelationKey]bool
}

func newSiblings(earlier []ChangeOp) siblings {
	s := siblings{
		patches: map[entity.Ref][]ChangeOp{},
		edges:   map[entity.RelationKey]bool{},
	}
	for _, op := range earlier {
		switch op.Kind {
		case ChangeCreate:
			s.creates = append(s.creates, op)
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

// patchesOf returns the earlier patches of row ref that build on create origin,
// or on the stored row when origin is 0.
func (s siblings) patchesOf(ref entity.Ref, origin int) []ChangeOp {
	var out []ChangeOp
	for _, op := range s.patches[ref] {
		if op.Origin == origin {
			out = append(out, op)
		}
	}
	return out
}

// gone reports whether an earlier op deletes entity id, or its given face.
func (s siblings) gone(id string, face entity.Face) bool {
	return slices.ContainsFunc(s.deletes, func(d entity.Ref) bool {
		return d.ID == id && (d.Face.IsImplicit() || d.Face == face)
	})
}

// created returns the earlier creates of entity id, in order: that of one
// face, or of every face for an implicit one.
func (s siblings) created(id string, face entity.Face) []ChangeOp {
	var out []ChangeOp
	for _, op := range s.creates {
		if op.Ref.ID == id && (face.IsImplicit() || op.Ref.Face == face) {
			out = append(out, op)
		}
	}
	return out
}

// mentions reports whether any earlier op acts on entity id or relates it.
func (s siblings) mentions(id string) bool {
	if len(s.created(id, entity.ImplicitFace)) > 0 {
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

// rows returns, per row an earlier op creates or patches, the values those ops
// give it. The entities hold only those values.
func (s siblings) rows() []*entity.Entity {
	byRef := map[entity.Ref][]ChangeOp{}
	for _, op := range s.creates {
		byRef[op.Ref] = append(byRef[op.Ref], op)
	}
	for ref, ops := range s.patches {
		byRef[ref] = append(byRef[ref], ops...)
	}
	out := make([]*entity.Entity, 0, len(byRef))
	for ref, ops := range byRef {
		out = append(out, &entity.Entity{
			ID: ref.ID, Type: ops[0].Type, Face: ref.Face, Properties: foldPatches(ops...).Properties,
		})
	}
	return out
}

// highest is the highest number that a generated id of an earlier create
// holds in the series of prefix.
func (s siblings) highest(prefix string) int {
	top := 0
	for _, op := range s.creates {
		if n, ok := entity.SequentialNumber(op.Ref.ID, prefix); ok && op.Generated {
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

func (w withSiblings) HighestReserved(ctx context.Context, st store.Store, prefix string) (int, error) {
	n, err := w.ReservedIDs.HighestReserved(ctx, st, prefix)
	return max(n, w.sib.highest(prefix)), err
}

// foldPatches merges ops on one row into the patch that has their combined
// effect. A later op wins.
func foldPatches(ops ...ChangeOp) entity.Patch {
	set, unset := map[string]any{}, map[string]bool{}
	var out entity.Patch
	for _, op := range ops {
		for name, v := range op.Values {
			set[name] = v
			delete(unset, name)
		}
		for _, name := range op.Unset {
			unset[name] = true
			delete(set, name)
		}
		if op.Content != nil {
			out.Content = op.Content
		}
	}
	if len(set) > 0 {
		out.Properties = set
	}
	out.MetaUnset = slices.Sorted(maps.Keys(unset))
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

// checkShape refuses an op with a field its kind does not use, and an id that
// also names a face. Both would pass the checks and then mean something else
// when the op is applied.
func (op ChangeOp) checkShape() error {
	ids := []string{op.Ref.ID, op.Relation.From, op.Relation.To}
	if slices.ContainsFunc(ids, func(id string) bool { return strings.Contains(id, "@") }) {
		return errors.New("entitymanager: Plan: an id may not name a face; use the face field")
	}
	onEdge := op.Kind == ChangeRelate || op.Kind == ChangeUnrelate
	noValues := op.Kind == ChangeDelete || op.Kind == ChangeUnrelate
	switch {
	case onEdge && (op.Ref != entity.Ref{} || op.Type != ""),
		!onEdge && op.Relation != entity.RelationKey{},
		op.Kind != ChangeCreate && (op.Prefix != "" || op.Variant != ""),
		op.Kind != ChangePatch && (len(op.Unset) > 0 || len(op.Rows) > 0),
		noValues && (len(op.Values) > 0 || op.Content != nil):
		return fmt.Errorf("entitymanager: Plan: a field that a %s does not use is set", op.Kind)
	}
	return nil
}
