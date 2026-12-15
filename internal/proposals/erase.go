package proposals

import (
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// End is one entity that an op names: its target, or one end of its relation.
//
// The proposer may know that the entity exists when Own is set, or when it can
// read Lookup now. Otherwise the entity is hidden, deleted or erased, and the
// proposer must not learn which. [Upkeep.EraseEntity], [Upkeep.RenameEntity], a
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

// about reports whether a change of the stored row ref is about e. The implicit
// face is the whole entity. One content state matches on Lookup, so a proposed
// state that is not stored yet belongs to the entity, not to that state.
func (e End) about(ref entity.Ref) bool {
	if e.Own || e.Erased || e.Ref.ID != ref.ID {
		return false
	}
	return ref.Face.IsImplicit() || e.Lookup == ref
}

// following returns the indexes of the ends that a change of the stored row ref
// is about.
func following(ends []End, ref entity.Ref) []int {
	var out []int
	for i, e := range ends {
		if e.about(ref) {
			out = append(out, i)
		}
	}
	return out
}

// IndexedRef is one row that the ops of a changeset name, as a backend indexes
// it. It has all that a lookup by entity and the [Sweeper] need, so neither
// decodes a changeset.
type IndexedRef struct {
	// Ref is [End.Lookup].
	Ref entity.Ref
	// Own is [End.Own].
	Own bool
	// Undecided reports that a pending or applying op names it. It does not
	// depend on the time.
	Undecided bool
}

// IndexRefs returns the rows that the ops of cs name, each once. An erased end is
// not among them.
func IndexRefs(cs Changeset) []IndexedRef {
	var out []IndexedRef
	for i, ends := range Ends(cs.Ops) {
		undecided := cs.Ops[i].State == OpPending || cs.Ops[i].State == OpApplying
		for _, e := range ends {
			if e.Erased {
				continue
			}
			at := slices.IndexFunc(out, func(r IndexedRef) bool { return r.Ref == e.Lookup && r.Own == e.Own })
			if at < 0 {
				at = len(out)
				out = append(out, IndexedRef{Ref: e.Lookup, Own: e.Own})
			}
			out[at].Undecided = out[at].Undecided || undecided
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

// ApplyErase erases the row ref from the ops of cs per [Upkeep.EraseEntity] and
// reports whether cs changed. It leaves the revision alone, so that its proposer
// cannot tell. A caller that has to notice it looks at [Erasure].
func ApplyErase(cs *Changeset, ref entity.Ref) bool {
	changed := false
	pinned := storedCreates(cs.Ops)
	for i, ends := range Ends(cs.Ops) {
		gone := following(ends, ref)
		if len(gone) == 0 {
			continue
		}
		cs.Ops[i] = erased(cs.Ops[i], gone)
		changed = true
	}
	for _, i := range pinned {
		cs.Ops[i].AddsFace = changed
	}
	return changed
}

// storedCreates returns the indexes of the creates that are not the proposer's own
// because an accepted op stored their entity. An erasure may blank the id of that
// op, so [ApplyErase] marks them as adding a state: else they would look like the
// proposer's own again.
func storedCreates(ops []Op) []int {
	h := historyOf(ops)
	var out []int
	for i, op := range ops {
		if op.Kind == OpCreate && op.State != OpAccepted && !op.AddsFace && h.stored[op.Target.ID] {
			out = append(out, i)
		}
	}
	return out
}

// ApplyEraseRelation erases the content of the ops of cs on the relation key per
// [Upkeep.EraseRelation] and reports whether cs changed. The ids stay.
func ApplyEraseRelation(cs *Changeset, key entity.RelationKey) bool {
	changed := false
	for i, ends := range Ends(cs.Ops) {
		op := cs.Ops[i]
		if op.Erased || op.Relation == nil || ends[0].Own || ends[1].Own {
			continue
		}
		if r := op.Relation; r.From != key.Tail() || r.Type != key.Type || r.To != key.To {
			continue
		}
		cs.Ops[i] = erased(op, nil)
		changed = true
	}
	return changed
}

// ApplyMoveFaces moves the ops of cs between the faces of entity id per
// [Upkeep.MoveFaces] and reports whether cs changed.
func ApplyMoveFaces(cs *Changeset, id string, moves map[entity.Face]entity.Face, now time.Time) bool {
	changed := false
	for i, ends := range Ends(cs.Ops) {
		op := &cs.Ops[i]
		from := ends[0].Ref.Face
		to, ok := moves[from]
		row := entity.Ref{ID: id, Face: from}
		if !ok || ends[0].Ref != row || ends[0].Lookup != row || !ends[0].about(row) {
			continue
		}
		if op.Relation != nil && from.IsImplicit() {
			continue
		}
		size := op.Size()
		if op.Relation == nil {
			op.Target.Face = to
		} else {
			rel := *op.Relation
			rel.From.Face = to
			op.Relation = &rel
		}
		keepSize(op, size)
		changed = true
	}
	if changed {
		touch(cs, now)
	}
	return changed
}

// keepSize makes op count as size again after its ids or faces changed.
func keepSize(op *Op, size int) {
	op.SizeShift -= op.Size() - size
}

// erased is op without its content, and without the ids of its ends gone.
func erased(op Op, gone []int) Op {
	size := op.Size()
	op.Erased, op.BaseVersion, op.Warnings, op.Resolved = true, "", nil, nil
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

// Counted returns apply, counting in n the changesets it changes.
func Counted(n *int, apply func(cs *Changeset) bool) func(cs *Changeset) bool {
	return func(cs *Changeset) bool {
		if !apply(cs) {
			return false
		}
		*n++
		return true
	}
}
