package entitymanager

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// applyDelete is one selected delete.
type applyDelete struct {
	applyUnit

	ref   entity.Ref
	takes deleteTakes
	run   deletion
	// owner is the delete that takes this entity along. Nil: none does, and
	// the delete runs itself.
	owner *applyDelete
	// guarded and stored report how far the delete came, for its undo.
	guarded, stored bool
	prepared        func() context.Context
}

// deleteTakes is what a delete removes: the rows it names, its relations and
// the entities it owns with theirs.
type deleteTakes struct {
	rows      []*entity.Entity
	relations []*entity.Relation
	owned     []string
	// siblings are the other faces the caller can read, for the delete of a face.
	siblings map[entity.Face]bool
	// whole reports that no row of the entity stays that the caller can read.
	whole bool
}

func newDeleteTakes(
	rows []*entity.Entity, incoming, outgoing []*entity.Relation, owned []ownedDeletion,
) deleteTakes {
	t := deleteTakes{rows: rows, whole: true}
	seen := map[entity.RelationKey]bool{}
	add := func(rels []*entity.Relation) {
		for _, r := range rels {
			if !seen[r.Identity()] {
				seen[r.Identity()] = true
				t.relations = append(t.relations, r)
			}
		}
	}
	add(incoming)
	add(outgoing)
	for _, o := range owned {
		t.owned = append(t.owned, o.id)
		add(o.capture.incoming)
		add(o.capture.outgoing)
	}
	return t
}

// identity identifies everything the delete takes along, hidden or not. It
// must not leave the server.
func (t deleteTakes) identity() string {
	return fmt.Sprintf("%s %s %t", rowsVersion(t.rows), takesDigest(t.relations, t.owned), t.whole)
}

// takesDigest identifies a set of relations and owned entities.
func takesDigest(relations []*entity.Relation, owned []string) string {
	parts := make([]string, 0, len(relations)+len(owned))
	for _, r := range relations {
		parts = append(parts, strings.Join([]string{"r", r.From, string(r.FromFace), r.Type, r.To}, "\x00"))
	}
	for _, id := range owned {
		parts = append(parts, "e\x00"+id)
	}
	slices.Sort(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x01")))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// DeletePreview lists what a delete takes along, as far as the principal can
// read it.
type DeletePreview struct {
	// Owned are the entities that the deleted one owns.
	Owned []OwnedEntity
	// Relations are those with two readable ends.
	Relations []entity.RelationKey
	// Digest goes into [ApplyOp.TakeAlong], so that Apply deletes nothing
	// readable that the reviewer did not see.
	Digest string
	// Warnings always says that items the reader cannot see may go too.
	Warnings []entity.Warning
}

// OwnedEntity names an entity in a [DeletePreview].
type OwnedEntity struct{ ID, Type string }

const warningDeletesHidden = "delete_may_take_hidden"

// PreviewDelete returns what accepting the delete of ref takes along. An
// entity the principal cannot read is reported as missing; after that the
// principal needs the right to delete it, so a context in proposal mode is
// refused. A refusal leaves no audit record, because nothing was attempted. The
// answer can depend on relations the principal cannot see, as that of a delete
// does, so the caller limits the rate and logs refusals.
func (c *Changesets) PreviewDelete(ctx context.Context, ref entity.Ref) (*DeletePreview, error) {
	deps := c.m.deps
	deps.Audit = audit.Nop{}
	m := &Manager{deps: deps, fieldGate: true}
	takes, err := judgeDelete(ctx, m, ref)
	if err != nil {
		return nil, err
	}
	return previewTakes(ctx, m, takes)
}

// previewTakes keeps the part of takes that the principal can read.
func previewTakes(ctx context.Context, m *Manager, takes deleteTakes) (*DeletePreview, error) {
	ids := slices.Clone(takes.owned)
	for _, r := range takes.relations {
		ids = append(ids, r.From, r.To)
	}
	slices.Sort(ids)
	gate, err := newEndpointGate(ctx, m, slices.Compact(ids), true)
	if err != nil {
		return nil, err
	}
	out := &DeletePreview{Warnings: []entity.Warning{{
		Code: warningDeletesHidden, Detail: "relations and entities that you cannot see may be deleted too",
	}}}
	var owned []string
	for _, id := range takes.owned {
		ok, vErr := gate.endpointVisible(ctx, id, entity.ImplicitFace)
		if vErr != nil {
			return nil, vErr
		}
		if ok {
			owned = append(owned, id)
			out.Owned = append(out.Owned, OwnedEntity{ID: id, Type: gate.family(id).typ})
		}
	}
	var relations []*entity.Relation
	for _, r := range takes.relations {
		from, vErr := gate.endpointVisible(ctx, r.From, r.FromFace)
		if vErr != nil {
			return nil, vErr
		}
		to, vErr := gate.endpointVisible(ctx, r.To, entity.ImplicitFace)
		if vErr != nil {
			return nil, vErr
		}
		if from && to {
			relations = append(relations, r)
			out.Relations = append(out.Relations, r.Identity())
		}
	}
	out.Digest = takesDigest(relations, owned)
	return out, nil
}

// judgeDelete gates and authorizes a delete of ref, the whole entity for an
// implicit face, with all it takes along. m may be a planning handle.
func judgeDelete(ctx context.Context, m *Manager, ref entity.Ref) (deleteTakes, error) {
	if !ref.Face.IsImplicit() {
		return judgeFaceDelete(ctx, m, ref)
	}
	st, id := m.deps.Store, ref.ID
	rows, _, err := familyToDelete(ctx, m, id)
	if err != nil {
		return deleteTakes{}, err
	}
	incoming, outgoing, err := incidentRelations(ctx, st, id)
	if err != nil {
		return deleteTakes{}, err
	}
	if cErr := m.authorizeCascadeRelations(ctx, st, id, nil, incoming, outgoing); cErr != nil {
		return deleteTakes{}, cErr
	}
	owned, err := prepareOwnedDeletes(ctx, m, st, id, outgoing)
	if err != nil {
		return deleteTakes{}, err
	}
	return newDeleteTakes(rows, incoming, outgoing, owned), nil
}

func judgeFaceDelete(ctx context.Context, m *Manager, ref entity.Ref) (deleteTakes, error) {
	st, gate := m.deps.Store, faceGateOf(m)
	row, err := readFaceToDelete(ctx, st, ref.ID, ref.Face)
	if err != nil {
		return deleteTakes{}, err
	}
	rows := []*entity.Entity{row}
	if rErr := requireReadableRow(ctx, gate, entity.FormatStateRef(ref.ID, ref.Face), rows); rErr != nil {
		return deleteTakes{}, rErr
	}
	if aErr := m.authorizeAndAudit(ctx, acl.WriteRequest{
		Op: acl.OpDelete, Subject: acl.NewEntitySubject(row.Type, ref.ID, ref.Face),
	}); aErr != nil {
		return deleteTakes{}, aErr
	}
	readable, err := readableSiblingFaces(ctx, gate, st, ref.ID, ref.Face)
	if err != nil {
		return deleteTakes{}, err
	}
	incoming, outgoing, last, _, err := faceDeleteEdges(ctx, st, ref.ID, ref.Face, readable)
	if err != nil {
		return deleteTakes{}, err
	}
	if cErr := m.authorizeCascadeRelations(ctx, st, ref.ID, nil, incoming, outgoing); cErr != nil {
		return deleteTakes{}, cErr
	}
	takes := newDeleteTakes(rows, incoming, outgoing, nil)
	takes.siblings, takes.whole = readable, last
	return takes, nil
}

func incidentRelations(
	ctx context.Context, st store.Store, id string,
) (incoming, outgoing []*entity.Relation, err error) {
	if incoming, err = collectIncidentRelations(ctx, st, id, store.DirectionIncoming); err != nil {
		return nil, nil, err
	}
	outgoing, err = collectIncidentRelations(ctx, st, id, store.DirectionOutgoing)
	return incoming, outgoing, err
}

// takesNow reads on view what the delete of ref takes along, without a check.
// siblings are the faces that [judgeFaceDelete] found readable.
func takesNow(
	ctx context.Context, meta *metamodel.Metamodel, view store.Store, ref entity.Ref, siblings map[entity.Face]bool,
) (deleteTakes, error) {
	if !ref.Face.IsImplicit() {
		row, err := readFaceToDelete(ctx, view, ref.ID, ref.Face)
		if err != nil {
			return deleteTakes{}, err
		}
		incoming, outgoing, last, _, err := faceDeleteEdges(ctx, view, ref.ID, ref.Face, siblings)
		takes := newDeleteTakes([]*entity.Entity{row}, incoming, outgoing, nil)
		takes.whole = last
		return takes, err
	}
	rows, err := familyRows(ctx, view, ref.ID)
	if err != nil {
		return deleteTakes{}, err
	}
	incoming, outgoing, err := incidentRelations(ctx, view, ref.ID)
	if err != nil {
		return deleteTakes{}, err
	}
	var owned []ownedDeletion
	for _, id := range ownedChildIDs(meta, ref.ID, outgoing) {
		family, fErr := familyRows(ctx, view, id)
		if fErr != nil {
			return deleteTakes{}, fErr
		}
		if len(family) == 0 {
			continue
		}
		in, out, rErr := incidentRelations(ctx, view, id)
		if rErr != nil {
			return deleteTakes{}, rErr
		}
		owned = append(owned, ownedDeletion{id: id, capture: &cascadeCapture{incoming: in, outgoing: out}})
	}
	return newDeleteTakes(rows, incoming, outgoing, owned), nil
}

// judgeDeletes authorizes the selected deletes, compares them with what the
// reviewer saw, and refuses every other selected op on something they remove.
func (a *applyRun) judgeDeletes(ctx context.Context) error {
	once := map[string]bool{}
	for _, op := range a.req.Ops {
		if op.State != ChangeSelected || op.Kind != ChangeDelete {
			continue
		}
		if once[op.Ref.ID] {
			a.refuse(op.Seq, &ChangeConflictError{Reason: "accept the deletes of one entity one by one"})
			continue
		}
		once[op.Ref.ID] = true
		d := &applyDelete{
			ref:       op.Ref,
			applyUnit: applyUnit{seqs: []int{op.Seq}, editedBy: op.EditedBy, commits: &commitList{}},
		}
		if err := a.judgeOneDelete(a.as(ctx, op.EditedBy), op, d); err != nil {
			a.refuse(op.Seq, err)
			continue
		}
		a.deletes = append(a.deletes, d)
	}
	if len(a.deletes) == 0 {
		return nil
	}
	taken := len(a.relations.rp.scope.pre)
	for _, d := range a.deletes {
		taken += len(d.takes.rows) + len(d.takes.relations) + len(d.takes.owned)
		d.owner = a.ownerOf(d)
	}
	if taken > maxTakeAlong {
		return fmt.Errorf("the selected deletes remove more than %d items at once; accept fewer of them", maxTakeAlong)
	}
	a.refuseOverlap()
	return nil
}

// judgeOneDelete fills in d. What the delete takes along is compared only for
// what the reviewer can read; the stored rows are compared as a whole, with
// one fixed text, so a hidden change shows as no more than "changed".
func (a *applyRun) judgeOneDelete(ctx context.Context, op ApplyOp, d *applyDelete) error {
	var err error
	if d.takes, err = judgeDelete(ctx, a.m, op.Ref); err != nil {
		return err
	}
	if d.takes.rows[0].Type != op.Type {
		return &ChangeConflictError{Reason: "the entity has another type now"}
	}
	if op.Ref.Face.IsImplicit() && len(a.m.deps.Meta.Entities[op.Type].Faces) > 0 {
		return &ChangeConflictError{Reason: "the entity has faces; delete each face by itself"}
	}
	if rowsVersion(d.takes.rows) != op.BaseVersion {
		return &ChangeConflictError{Reason: "the entity " + reasonChanged}
	}
	seen, err := previewTakes(ctx, a.m, d.takes)
	if err != nil {
		return err
	}
	if len(seen.Owned)+len(seen.Relations) > 0 && seen.Digest != op.TakeAlong {
		return &ChangeConflictError{
			Reason: "the delete takes along more or other items than you saw; look at them again",
		}
	}
	switch {
	case !op.Ref.Face.IsImplicit():
		d.run, err = prepareFaceDelete(ctx, a.m, op.Ref.ID, op.Ref.Face, true, deleteExpect{})
	case SupportsSoftDelete(a.m):
		d.run, err = prepareSoftDelete(ctx, a.m, op.Ref.ID, deleteExpect{})
	default:
		d.run, err = prepareFamilyDelete(ctx, a.m, op.Ref.ID, true, deleteExpect{})
	}
	return err
}

// ownerOf returns the selected delete that takes the whole entity of d along.
func (a *applyRun) ownerOf(d *applyDelete) *applyDelete {
	for _, o := range a.deletes {
		if o != d && slices.Contains(o.takes.owned, d.ref.ID) {
			return o
		}
	}
	return nil
}

// refuseOverlap refuses a selected write of a row or relation that a selected
// delete removes. Its text does not say which entity is in the way: the
// reviewer may not be able to read that one.
func (a *applyRun) refuseOverlap() {
	ids, faces, relations := map[string]bool{}, map[entity.Ref]bool{}, map[entity.RelationKey]bool{}
	for _, d := range a.deletes {
		if d.takes.whole {
			ids[d.ref.ID] = true
		}
		faces[d.ref] = true
		for _, id := range d.takes.owned {
			ids[id] = true
		}
		for _, r := range d.takes.relations {
			relations[r.Identity()] = true
		}
	}
	gone := func(id string, face entity.Face) bool {
		return ids[id] || (!face.IsImplicit() && faces[entity.Ref{ID: id, Face: face}])
	}
	overlap := &ChangeConflictError{Reason: "another selected change deletes something that this change needs"}
	for _, op := range a.req.Ops {
		if op.State != ChangeSelected {
			continue
		}
		switch op.Kind {
		case ChangeCreate, ChangePatch:
			if gone(op.Ref.ID, op.Ref.Face) {
				a.refuse(op.Seq, overlap)
			}
		case ChangeRelate, ChangeUnrelate:
			key := op.Relation
			if relations[key] || gone(key.From, key.FromFace) || gone(key.To, entity.ImplicitFace) {
				a.refuse(op.Seq, overlap)
			}
		case ChangeDelete:
		}
	}
	refuseRefs := func(row *foldedRow, before, after map[string]any) {
		for _, delta := range rowRefDeltas(a.m.deps.Meta, row.typ, before, after) {
			if slices.ContainsFunc(delta.add, func(id string) bool { return ids[id] }) {
				a.refuse(row.lastSeq(), overlap)
			}
		}
	}
	for _, c := range a.creates {
		refuseRefs(c.foldedRow, nil, c.patch.Properties)
	}
	for _, u := range a.updates {
		if u.stored != nil {
			refuseRefs(u.foldedRow, u.stored.Properties, u.updated.Properties)
		}
	}
}

// requireSameTakes fails with [errApplyStale] when the delete would remove
// anything else than what was judged. It reads on view, before any write.
func (d *applyDelete) requireSameTakes(ctx context.Context, m *Manager, view store.Store) error {
	now, err := takesNow(ctx, m.deps.Meta, view, d.ref, d.takes.siblings)
	if isMissing(err) {
		return errApplyStale
	}
	if err != nil {
		return err
	}
	if now.identity() != d.takes.identity() {
		return errApplyStale
	}
	return nil
}
