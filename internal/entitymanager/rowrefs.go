package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// ruleKindRowRefs is the [acl.Decision.RuleKind] of a write refused because
// it would change a rows value that holds a reference the writer cannot
// read (TKT-9KSM2MR).
const ruleKindRowRefs = "row-refs"

// rowRefDelta is how one write changes the references of one row ref: the
// ids it adds, the ids it no longer holds, and the ids it held before.
type rowRefDelta struct {
	ref    metamodel.RowRef
	before []string
	add    []string
	remove []string
}

// rowRefDeltas compares the row refs of typ in before and after. Only a
// ref whose set of ids changed is returned, so an unchanged cell never adds
// or removes an edge: a rename of a target or a hand-deleted edge is left
// as it is.
func rowRefDeltas(meta *metamodel.Metamodel, typ string, before, after map[string]any) []rowRefDelta {
	var out []rowRefDelta
	for _, ref := range meta.RowRefsOf(typ) {
		was := metamodel.RowRefTargets(before[ref.Property], ref.Fields)
		now := metamodel.RowRefTargets(after[ref.Property], ref.Fields)
		d := rowRefDelta{ref: ref, before: was, add: missingFrom(now, was), remove: missingFrom(was, now)}
		if len(d.add) > 0 || len(d.remove) > 0 {
			out = append(out, d)
		}
	}
	return out
}

func missingFrom(ids, in []string) []string {
	var out []string
	for _, id := range ids {
		if !slices.Contains(in, id) {
			out = append(out, id)
		}
	}
	return out
}

// checkRowRefs refuses a write of e whose row refs the writer may not make;
// old is the stored row, nil on create. Read checks run first, so no ACL or
// relation rule is asked about a target the writer cannot read: stored refs
// ([refuseHiddenStoredRefs]), then added ids ([checkAddedRefs]), then the
// edge creates and deletes the sync will make ([probeRowRefEdge]).
func checkRowRefs(ctx context.Context, m *Manager, e, old, judged *entity.Entity) error {
	if judged == nil {
		judged = e
	}
	var before map[string]any
	if old != nil {
		before = old.Properties
	}
	deltas := rowRefDeltas(m.deps.Meta, e.Type, before, e.Properties)
	if len(deltas) == 0 {
		return nil
	}
	gate := faceGateOf(m)
	for _, d := range deltas {
		if err := refuseHiddenStoredRefs(ctx, m, gate, d); err != nil {
			return auditRowRefDenial(ctx, m, acl.OpUpdate, d, e, err)
		}
		if err := checkAddedRefs(ctx, m, gate, d); err != nil {
			return err
		}
	}
	for _, d := range deltas {
		if len(d.add) > 0 {
			if err := probeRowRefEdge(ctx, m, acl.OpCreate, d.ref.Relation, e); err != nil {
				return err
			}
		}
		if len(d.remove) > 0 {
			if err := probeRowRefEdge(ctx, m, acl.OpDelete, d.ref.Relation, e); err != nil {
				return err
			}
		}
		if err := checkRowRefEdgeGate(ctx, m, judged, old, d); err != nil {
			return err
		}
	}
	return nil
}

// RowRefEdgeGate is the relation affordance gate of a transport that has
// one, for a handle that is not [FieldGated]. A row ref write may not add or
// remove an edge the caller could not add or remove by hand.
type RowRefEdgeGate interface {
	RelationCreatable(ctx context.Context, from *entity.Entity, relType string) (bool, error)
	RelationRemovable(ctx context.Context, from *entity.Entity, relType string) (bool, error)
}

type rowRefEdgeGateKey struct{}

// WithRowRefEdgeGate returns ctx carrying gate for the row ref writes of the
// operation. A transport attaches it once per request.
func WithRowRefEdgeGate(ctx context.Context, gate RowRefEdgeGate) context.Context {
	return context.WithValue(ctx, rowRefEdgeGateKey{}, gate)
}

// checkRowRefEdgeGate asks the relation rules about the edges d adds, judged
// on e, and removes, judged on old. A [FieldGated] handle asks its own gate
// and no transport's.
func checkRowRefEdgeGate(ctx context.Context, m *Manager, e, old *entity.Entity, d rowRefDelta) error {
	if fieldGated(m) {
		return checkRowRefRules(ctx, m, e, old, d)
	}
	gate, _ := ctx.Value(rowRefEdgeGateKey{}).(RowRefEdgeGate)
	if gate == nil {
		return nil
	}
	if len(d.add) > 0 {
		ok, err := gate.RelationCreatable(ctx, e, d.ref.Relation)
		if err != nil {
			return err
		}
		if !ok {
			return auditRowRefDenial(ctx, m, acl.OpCreate, d, e, rowRefEdgeDenied(d.ref, "create"))
		}
	}
	if len(d.remove) > 0 && old != nil {
		ok, err := gate.RelationRemovable(ctx, old, d.ref.Relation)
		if err != nil {
			return err
		}
		if !ok {
			return auditRowRefDenial(ctx, m, acl.OpDelete, d, e, rowRefEdgeDenied(d.ref, "remove"))
		}
	}
	return nil
}

func checkRowRefRules(ctx context.Context, m *Manager, e, old *entity.Entity, d rowRefDelta) error {
	key := entity.RelationKey{From: e.ID, FromFace: relationTail(m, d.ref.Relation, e.Face), Type: d.ref.Relation}
	if len(d.add) > 0 {
		if err := checkRelationCreate(ctx, m, key, e); err != nil {
			return err
		}
	}
	if len(d.remove) > 0 && old != nil {
		return checkRelationRemove(ctx, m, key, old)
	}
	return nil
}

// checkNewRowRefs checks the refs in the rows properties of a new entity e.
// Which refs are added comes from the caller's values; the `relations:` rules
// judge the row the create stores (newRow), so a template default or a
// computed value they read counts.
func checkNewRowRefs(ctx context.Context, m *Manager, e *entity.Entity, opts entity.CreateOptions) error {
	if len(rowRefDeltas(m.deps.Meta, e.Type, nil, e.Properties)) == 0 {
		return nil
	}
	caller := &entity.Entity{ID: opts.ID, Type: e.Type, Face: opts.Face, Properties: e.Properties}
	row, err := newRow(ctx, m, e, opts)
	if err != nil {
		return err
	}
	row.ID, row.Face = opts.ID, opts.Face
	return checkRowRefs(ctx, m, caller, nil, row)
}

// auditRowRefDenial records a refusal err of a row ref write as a
// denied write on the edge of d, and returns err.
func auditRowRefDenial(ctx context.Context, m *Manager, op acl.Op, d rowRefDelta, e *entity.Entity, err error) error {
	var fe *acl.ForbiddenError
	if errors.As(err, &fe) {
		req := relationRequest(m.deps.Meta, op, d.ref.Relation, e.Type, e.ID, relationTail(m, d.ref.Relation, e.Face))
		m.deps.Audit.Record(deniedWriteRecord(ctx, fe.Decision, req))
	}
	return err
}

func rowRefEdgeDenied(ref metamodel.RowRef, op string) error {
	return &acl.ForbiddenError{Decision: acl.Decision{
		Reason:   "you may not " + op + " " + ref.Relation + " relations through " + ref.Property,
		RuleKind: ruleKindRowRefs, RuleID: "-",
	}}
}

// probeRowRefEdge asks the ACL whether the writer may make op on an edge of
// relType from e before the entity write, so a refused edge stops it. A
// refusal is audited as a denied write.
func probeRowRefEdge(ctx context.Context, m *Manager, op acl.Op, relType string, e *entity.Entity) error {
	req := relationRequest(m.deps.Meta, op, relType, e.Type, e.ID, relationTail(m, relType, e.Face))
	return m.authorizeAndAudit(ctx, req)
}

func refuseHiddenStoredRefs(ctx context.Context, m *Manager, gate faceReadGate, d rowRefDelta) error {
	if gate == nil || len(d.before) == 0 {
		return nil
	}
	fams, err := lookupFamilies(ctx, m.deps.Store, d.before)
	if err != nil {
		return err
	}
	readable, err := readableFamilies(ctx, gate, fams)
	if err != nil {
		return err
	}
	for _, id := range d.before {
		if _, ok := fams[id]; ok && !readable[id] {
			return &acl.ForbiddenError{Decision: acl.Decision{
				Reason:   d.ref.Property + " holds references you cannot read",
				RuleKind: ruleKindRowRefs, RuleID: "-",
			}}
		}
	}
	return nil
}

func checkAddedRefs(ctx context.Context, m *Manager, gate faceReadGate, d rowRefDelta) error {
	if len(d.add) == 0 {
		return nil
	}
	fams, err := lookupFamilies(ctx, m.deps.Store, d.add)
	if err != nil {
		return err
	}
	readable, err := readableFamilies(ctx, gate, fams)
	if err != nil {
		return err
	}
	for _, id := range d.add {
		fam := fams[id]
		switch {
		case !readable[id]:
			return rowRefInvalid(d.ref, fmt.Sprintf("no entity %q", id))
		case fam.typ != d.ref.Target:
			return rowRefInvalid(d.ref, fmt.Sprintf("%q is not a %s", id, d.ref.Target))
		}
	}
	return nil
}

// readableFamilies reports, per id of fams, whether the caller can read some
// face of that family, asking gate once for all of them. A nil gate reads
// every family; a family with no face is not readable.
func readableFamilies(ctx context.Context, gate faceReadGate, fams map[string]entityFamily) (map[string]bool, error) {
	out := make(map[string]bool, len(fams))
	if gate == nil {
		for id := range fams {
			out[id] = true
		}
		return out, nil
	}
	if len(fams) == 0 {
		return out, nil
	}
	set, err := askFaceGate(ctx, gate,
		idsByType(slices.Collect(maps.Values(fams)), func(f entityFamily) (string, string) { return f.typ, f.id }))
	if err != nil {
		return nil, err
	}
	for id, fam := range fams {
		out[id] = slices.ContainsFunc(fam.faces, func(f entity.Face) bool { return set.readable(fam.typ, fam.id, f) })
	}
	return out, nil
}

func rowRefInvalid(ref metamodel.RowRef, msg string) error {
	return newValidationError([]*metamodel.ValidationError{{
		Type:     metamodel.ValidationErrorInvalidValue,
		Property: ref.Property,
		Message:  msg,
	}})
}

// syncRowRefs writes the edges a committed write of e changed: one edge of
// the ref's relation to each added id, and no edge to an id the value no
// longer holds. The writes go through [Manager.CreateRelation] and
// [Manager.DeleteRelation], so they are authorized and audited like any
// relation write. They are not in the entity's transaction; an edge that
// already exists or is already gone is not an error. Re-saving the same value
// does not repair a partial sync: the deltas compare stored values, not edges.
//
// The relation rules are not asked again: [checkRowRefs] judged the caller's
// references, and those of a template or create hook are the operator's.
func syncRowRefs(ctx context.Context, m *Manager, e, old *entity.Entity) error {
	m = withoutFieldGate(m)
	var before map[string]any
	if old != nil {
		before = old.Properties
	}
	var errs []error
	for _, d := range rowRefDeltas(m.deps.Meta, e.Type, before, e.Properties) {
		tail := relationTail(m, d.ref.Relation, e.Face)
		for _, id := range d.add {
			key := entity.RelationKey{From: e.ID, FromFace: tail, Type: d.ref.Relation, To: id}
			_, err := m.CreateRelation(ctx, key, entity.RelationOptions{})
			if err != nil && !errors.Is(err, ErrRelationAlreadyExists) {
				errs = append(errs, err)
			}
		}
		for _, id := range d.remove {
			key := entity.RelationKey{From: e.ID, FromFace: tail, Type: d.ref.Relation, To: id}
			if err := m.DeleteRelation(ctx, key); err != nil && !isMissing(err) {
				errs = append(errs, err)
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("entitymanager: %s saved, but its row reference edges are out of step: %w",
			e.ID, errors.Join(errs...))
	}
	return nil
}

func isMissing(err error) bool {
	return errors.Is(err, store.ErrNotFound) || errors.Is(err, ErrRelationNotFound) ||
		errors.Is(err, ErrEntityNotFound)
}
