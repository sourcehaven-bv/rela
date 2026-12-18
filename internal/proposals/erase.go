package proposals

import (
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// End is one entity that an op names: its target, or one end of its relation.
//
// The proposer may know that the entity exists when Own is set, or when it can
// read Lookup now. Otherwise the entity is hidden, deleted or erased, and the
// proposer must not learn which. [Store.EraseEntity], [Store.RenameEntity], a
// later append and what a proposer is shown all follow from this one rule.
type End struct {
	// Ref is the row. The target of a relation is an entity and has no face.
	Ref entity.Ref
	// Lookup is the row whose readability decides, or the entity when it has no
	// face. It differs from Ref for a content state that is not stored yet.
	Lookup entity.Ref
	// Own reports that only the changeset brings the row: a create that was
	// planned as one of a new entity, or an op that builds on it per
	// [Op.Origin]. That ends once an accepted op names the id as such an end,
	// because then the entity is stored.
	Own bool
	// Erased reports that the id was erased. Ref and Lookup are then zero.
	Erased bool
}

// following returns the indexes of the ends that a change of the stored entity id
// is about.
func following(ends []End, id string) []int {
	var out []int
	for i, e := range ends {
		if !e.Own && !e.Erased && e.Ref.ID == id {
			out = append(out, i)
		}
	}
	return out
}

// link is an end of an op as it is stored.
type link struct {
	ref entity.Ref
	// origin is the seq of the create it builds on, see [Op.Origin].
	origin int
	erased bool
}

// links returns the ends of op, the source of a relation first.
func links(op Op) []link {
	switch r := op.Relation; {
	case r != nil:
		to := entity.Ref{ID: r.To, Face: entity.ImplicitFace}
		return []link{{r.From, r.FromOrigin, r.FromErased}, {to, r.ToOrigin, r.ToErased}}
	case op.Kind == OpCreate:
		return []link{{op.Target, op.Seq, op.TargetErased}}
	default:
		return []link{{op.Target, op.Origin, op.TargetErased}}
	}
}

// Ends returns the ends of each of ops, which are all ops of one changeset.
func Ends(ops []Op) [][]End {
	h := historyOf(ops)
	out := make([][]End, len(ops))
	for i, op := range ops {
		for _, l := range links(op) {
			out[i] = append(out[i], h.end(l))
		}
	}
	return out
}

// history is what decides who brought a row.
type history struct {
	// creates holds the creates by seq.
	creates map[int]Op
	// stored holds the ids of the proposer's own creates that an accepted op
	// names, see accept.
	stored map[string]bool
}

func historyOf(ops []Op) history {
	h := history{creates: map[int]Op{}, stored: map[string]bool{}}
	for _, op := range ops {
		if op.Kind == OpCreate {
			h.creates[op.Seq] = op
		}
	}
	for _, op := range ops {
		if op.State != OpAccepted {
			continue
		}
		for _, l := range links(op) {
			h.accept(l)
		}
	}
	return h
}

// accept records an end of an accepted op that is about a create of the proposer.
// Any other end says nothing here: whether it still names an id depends on an
// erasure, and the proposer would see that in its own creates.
func (h history) accept(l link) {
	if create, ok := h.creates[l.origin]; ok && !create.AddsFace {
		h.stored[l.ref.ID] = true
	}
}

func (h history) end(l link) End {
	if l.erased {
		return End{Erased: true}
	}
	create, ok := h.creates[l.origin]
	if !ok || create.State == OpAccepted {
		return End{Ref: l.ref, Lookup: l.ref}
	}
	return End{
		Ref: l.ref, Lookup: entity.Ref{ID: l.ref.ID, Face: entity.ImplicitFace},
		Own: !create.AddsFace && !h.stored[l.ref.ID],
	}
}

// ApplyErase erases entity id from the ops of cs per [Store.EraseEntity] and
// reports whether cs changed. It leaves the revision alone, so that its proposer
// cannot tell. A caller that has to notice it looks at [Erasure].
func ApplyErase(cs *Changeset, id string) bool {
	changed := false
	for i, ends := range Ends(cs.Ops) {
		gone := following(ends, id)
		if len(gone) == 0 {
			continue
		}
		cs.Ops[i] = erased(cs.Ops[i], gone)
		changed = true
	}
	return changed
}

// erased is op without its content, and without the ids of its ends gone.
func erased(op Op, gone []int) Op {
	size := op.Size()
	op.Erased, op.BaseVersion, op.Warnings = true, "", nil
	op.Values = erasedValues(op.Values)
	if op.Body != nil {
		op.Body = &Text{}
	}
	if op.Relation != nil {
		rel := *op.Relation
		rel.Values = erasedValues(rel.Values)
		op.Relation = &rel
	}
	for _, end := range gone {
		switch {
		case op.Relation == nil:
			op.Target, op.TargetErased = entity.Ref{}, true
		case end == 0:
			op.Relation.From, op.Relation.FromErased = entity.Ref{}, true
		default:
			op.Relation.To, op.Relation.ToErased = "", true
		}
	}
	op.ErasedBytes = 0
	op.ErasedBytes = size - op.Size()
	return op
}

// erasedValues keeps only the names.
func erasedValues(vs []Value) []Value {
	out := make([]Value, 0, len(vs))
	for _, v := range vs {
		out = append(out, Value{Property: v.Property})
	}
	return out
}
