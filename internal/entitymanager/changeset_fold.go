package entitymanager

import (
	"errors"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
)

const (
	reasonChainBroken = "builds on another change that is not selected or was edited"
	reasonChanged     = "was changed after this change was proposed"
	reasonTwoCreates  = "another selected change creates the same entity; accept only one of them"
)

// foldedRow is the combined effect of the selected ops on one row.
type foldedRow struct {
	applyUnit

	ref entity.Ref
	typ string
	// create is the selected create of the row. Nil: the row is stored.
	create *ApplyOp
	patch  entity.Patch
	// chain holds, per property, every value the stored row may have: the
	// base of each selected op. bodies is the same for the body. by holds the
	// selected ops that name the property.
	chain  map[string][]any
	bodies []string
	by     map[string][]int
}

// bodyKey is the key of the body in [foldedRow.by], as the field gate and the
// access rules name it.
const bodyKey = acl.ContentField

// blame returns the ops that err is about: those that name its property.
// Without one, it is the create of the row, or else every op on it.
func (row *foldedRow) blame(err error) []int {
	for _, name := range refusedProperties(err) {
		if seqs := row.by[name]; len(seqs) > 0 {
			return seqs
		}
	}
	if row.create != nil {
		return []int{row.create.Seq}
	}
	return row.seqs
}

// wrap names the ops that err is about.
func (row *foldedRow) wrap(err error) error {
	if err == nil {
		return nil
	}
	return &unitError{seqs: row.blame(err), err: err}
}

func (row *foldedRow) lastSeq() int { return row.seqs[len(row.seqs)-1] }

// refuseRow records err for the ops on row that it is about.
func (a *applyRun) refuseRow(row *foldedRow, err error) {
	for _, seq := range row.blame(err) {
		a.refuse(seq, err)
	}
}

// refusedProperties returns the properties that err names, if any.
func refusedProperties(err error) []string {
	var out []string
	if v, ok := errors.AsType[*ValidationError](err); ok {
		for _, one := range v.Errors {
			out = append(out, topProperty(one.Property))
		}
	}
	if g, ok := errors.AsType[*transitions.GuardError](err); ok {
		out = append(out, g.Prop)
	}
	var denied interface{ DeniedProperty() string }
	if errors.As(err, &denied) && !refusesEdge(err) {
		out = append(out, denied.DeniedProperty())
	}
	return out
}

// refusesEdge reports whether err refuses adding or removing an edge. Such a
// refusal names a relation type, not a property of the row.
func refusesEdge(err error) bool {
	var edge interface{ RefusesEdge() bool }
	return errors.As(err, &edge) && edge.RefusesEdge()
}

// topProperty returns the property that a path into a row or list starts with.
func topProperty(path string) string {
	if i := strings.IndexAny(path, ".["); i > 0 {
		return path[:i]
	}
	return path
}

// fold merges the selected ops per row and checks, on the ops alone, that
// each builds on the one before it.
func (a *applyRun) fold() {
	rows := map[entity.Ref][]ApplyOp{}
	var order []entity.Ref
	for _, op := range a.req.Ops {
		if op.Kind == ChangeCreate || op.Kind == ChangePatch {
			if _, seen := rows[op.Ref]; !seen {
				order = append(order, op.Ref)
			}
			rows[op.Ref] = append(rows[op.Ref], op)
		}
		if op.State == ChangeSelected {
			a.requireCreates(op)
		}
	}
	for _, ref := range order {
		row := a.foldRow(rows[ref])
		switch {
		case row == nil:
		case row.create != nil:
			a.creates = append(a.creates, &applyCreate{foldedRow: row})
		default:
			a.updates = append(a.updates, &applyUpdate{foldedRow: row})
		}
	}
}

// requireCreates refuses op when it names an entity that a create of this
// changeset makes and that create is neither selected nor accepted. The id
// may by then belong to another entity.
func (a *applyRun) requireCreates(op ApplyOp) {
	if op.onEdge() {
		a.requireCreate(op.Seq, op.Relation.From, op.Relation.FromFace)
		a.requireCreate(op.Seq, op.Relation.To, entity.ImplicitFace)
		return
	}
	if op.Kind != ChangeCreate {
		a.requireCreate(op.Seq, op.Ref.ID, op.Ref.Face)
	}
}

// requireCreate is [applyRun.requireCreates] for one id. A create of another
// face of an entity says nothing about the faces that were there already.
func (a *applyRun) requireCreate(seq int, id string, face entity.Face) {
	missing := false
	for _, op := range a.req.Ops {
		if op.Kind != ChangeCreate || op.Ref.ID != id || (!face.IsImplicit() && op.Ref.Face != face) {
			continue
		}
		if op.State != ChangeOther {
			return
		}
		missing = missing || op.Generated || op.Ref.Face == face || op.Ref.Face.IsImplicit()
	}
	if missing {
		a.refuse(seq, &ChangeConflictError{Reason: "this change needs the change that creates " + id})
	}
}

// foldRow merges the selected ops among ops, all on one row and in order.
// It returns nil when none is selected. It refuses two creates: a proposer who
// lost sight of an entity can propose the same new face of it again.
func (a *applyRun) foldRow(ops []ApplyOp) *foldedRow {
	row := &foldedRow{
		applyUnit: applyUnit{commits: &commitList{}},
		ref:       ops[0].Ref, chain: map[string][]any{}, by: map[string][]int{},
	}
	var selected []ChangeOp
	var editors []string
	for i, op := range ops {
		if op.State != ChangeSelected {
			continue
		}
		if op.Kind == ChangeCreate {
			if row.create != nil {
				a.refuse(op.Seq, &ChangeConflictError{Reason: reasonTwoCreates})
			}
			row.create = &ops[i]
		}
		row.typ = op.Type
		row.seqs = append(row.seqs, op.Seq)
		if op.EditedBy != "" && !slices.Contains(editors, op.EditedBy) {
			editors = append(editors, op.EditedBy)
		}
		selected = append(selected, op.ChangeOp)
	}
	if len(selected) == 0 {
		return nil
	}
	row.editedBy = strings.Join(editors, ", ")
	row.patch = foldPatches(selected...)
	names := map[string]bool{}
	for _, op := range selected {
		for _, name := range op.touched() {
			names[name] = true
		}
	}
	for name := range names {
		a.chainProperty(row, ops, name)
	}
	if row.patch.Content != nil {
		a.chainBody(row, ops)
	}
	return row
}

// chainProperty refuses a selected op whose base for the property name is
// not the value of the selected op before it. So a change that was left out
// or edited never comes back through a later one. [applyRun.chainCreate]
// compares the first patch of a created row with what the create gives.
func (a *applyRun) chainProperty(row *foldedRow, ops []ApplyOp, name string) {
	var current any
	known := false
	for _, op := range ops {
		value, sets := op.Values[name]
		if !sets && !slices.Contains(op.Unset, name) {
			continue
		}
		if row.create != nil && !known && op.Kind == ChangePatch {
			current, known = op.Base[name], true
		}
		if op.State != ChangeSelected {
			continue
		}
		if op.Kind == ChangePatch {
			if known && !entity.SameValue(op.Base[name], current) {
				a.refuse(op.Seq, &ChangeConflictError{Property: name, Reason: reasonChainBroken})
			}
			row.chain[name] = append(row.chain[name], op.Base[name])
		}
		row.by[name] = append(row.by[name], op.Seq)
		current, known = value, true
	}
}

// chainBody is [applyRun.chainProperty] for the body.
func (a *applyRun) chainBody(row *foldedRow, ops []ApplyOp) {
	current, known := "", false
	for _, op := range ops {
		if op.Content == nil {
			continue
		}
		base := ""
		if op.BaseContent != nil {
			base = *op.BaseContent
		}
		if row.create != nil && !known && op.Kind == ChangePatch {
			current, known = base, true
		}
		if op.State != ChangeSelected {
			continue
		}
		if op.Kind == ChangePatch {
			if known && base != current {
				a.refuse(op.Seq, &ChangeConflictError{Reason: "the text " + reasonChainBroken})
			}
			row.bodies = append(row.bodies, base)
		}
		row.by[bodyKey] = append(row.by[bodyKey], op.Seq)
		current, known = *op.Content, true
	}
}

// keepChanges drops from row's patch what stored already holds, and puts the
// stored value back in updated. It refuses a property whose stored value is
// none that the ops build on. It reports whether a change is left.
func (a *applyRun) keepChanges(row *foldedRow, stored, updated *entity.Entity) bool {
	patch := entity.Patch{Properties: map[string]any{}}
	for name, chain := range row.chain {
		final, sets := row.patch.Properties[name]
		live, has := stored.Properties[name]
		switch {
		case entity.SameValue(live, final):
			delete(updated.Properties, name)
			if has {
				updated.Properties[name] = live
			}
			continue
		case !slices.ContainsFunc(chain, func(base any) bool { return entity.SameValue(live, base) }):
			a.refuse(row.by[name][0], &ChangeConflictError{Property: name, Reason: reasonChanged})
		}
		if sets {
			patch.Properties[name] = final
		} else {
			patch.MetaUnset = append(patch.MetaUnset, name)
		}
	}
	if body := row.patch.Content; body != nil && *body != stored.Content {
		patch.Content = body
		if !slices.Contains(row.bodies, stored.Content) {
			a.refuse(row.by[bodyKey][0], &ChangeConflictError{Reason: "the text " + reasonChanged})
		}
	}
	slices.Sort(patch.MetaUnset)
	row.patch = patch
	return len(patch.Properties)+len(patch.MetaUnset) > 0 || patch.Content != nil
}
