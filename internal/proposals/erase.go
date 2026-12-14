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

// follows reports whether a change of the stored entity id is about the end.
func (e End) follows(id string) bool { return !e.Own && !e.Erased && e.Ref.ID == id }

// Ends returns the ends of each of ops, which are all ops of one changeset.
func Ends(ops []Op) [][]End {
	h := historyOf(ops)
	out := make([][]End, len(ops))
	for i, op := range ops {
		switch r := op.Relation; {
		case r != nil:
			to := entity.Ref{ID: r.To, Face: entity.ImplicitFace}
			out[i] = []End{h.end(r.From, r.FromOrigin, r.FromErased), h.end(to, r.ToOrigin, r.ToErased)}
		case op.Kind == OpCreate:
			out[i] = []End{h.end(op.Target, op.Seq, op.TargetErased)}
		default:
			out[i] = []End{h.end(op.Target, op.Origin, op.TargetErased)}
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
		switch r := op.Relation; {
		case r != nil:
			h.accept(r.From.ID, r.FromOrigin)
			h.accept(r.To, r.ToOrigin)
		case op.Kind == OpCreate:
			h.accept(op.Target.ID, op.Seq)
		default:
			h.accept(op.Target.ID, op.Origin)
		}
	}
	return h
}

// accept records that an accepted op names id as the entity of create origin.
// Any other end says nothing here: whether it still names an id depends on an
// erasure, and the proposer would see that in its own creates.
func (h history) accept(id string, origin int) {
	if create, ok := h.creates[origin]; ok && !create.AddsFace {
		h.stored[id] = true
	}
}

// end is the end ref, which builds on create origin.
func (h history) end(ref entity.Ref, origin int, erased bool) End {
	if erased {
		return End{Erased: true}
	}
	create, ok := h.creates[origin]
	if !ok || create.State == OpAccepted {
		return End{Ref: ref, Lookup: ref}
	}
	return End{
		Ref: ref, Lookup: entity.Ref{ID: ref.ID, Face: entity.ImplicitFace},
		Own: !create.AddsFace && !h.stored[ref.ID],
	}
}

// ApplyErase erases entity id from the ops of cs per [Store.EraseEntity] and
// reports whether cs changed. It leaves the revision alone, so that its proposer
// cannot tell. A caller that has to notice it looks at [Erasure].
func ApplyErase(cs *Changeset, id string) bool {
	changed := false
	for i, ends := range Ends(cs.Ops) {
		first, last := ends[0].follows(id), ends[len(ends)-1].follows(id)
		if !first && !last {
			continue
		}
		cs.Ops[i] = erased(cs.Ops[i], first, last)
		changed = true
	}
	return changed
}

// erased is op without its content, and without the ids of its first and last
// end when those are to go. An op on an entity has one end.
func erased(op Op, first, last bool) Op {
	size := op.Size()
	op.Erased, op.BaseVersion, op.Warnings = true, "", nil
	op.Values = erasedValues(op.Values)
	if op.Body != nil {
		op.Body = &Text{}
	}
	if op.Relation == nil {
		op.Target, op.TargetErased = entity.Ref{}, true
	} else {
		rel := *op.Relation
		rel.Values = erasedValues(rel.Values)
		if first {
			rel.From, rel.FromErased = entity.Ref{}, true
		}
		if last {
			rel.To, rel.ToErased = "", true
		}
		op.Relation = &rel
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
