package entitymanager

import (
	"context"
	"errors"
	"fmt"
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

// checkRowRefs refuses a write of e whose row refs the writer may not make.
// old is the stored row, nil on create. The order is load-bearing:
//
//  1. A changed rows value whose stored refs include an existing entity the
//     writer cannot read is refused. A reader who sees the value redacted
//     must not erase what it cannot see.
//  2. Every added id must name a readable entity of the ref's target type.
//     A missing and a hidden id fail with the same message.
//  3. Only then is the relation create asked of the ACL, so no relation
//     rule runs against a target the writer cannot read.
func checkRowRefs(ctx context.Context, m *Manager, e, old *entity.Entity) error {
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
			return err
		}
		if err := checkAddedRefs(ctx, m, gate, d); err != nil {
			return err
		}
	}
	for _, d := range deltas {
		if len(d.add) == 0 {
			continue
		}
		if err := CheckRelate(ctx, m, d.ref.Relation, e.Type, e.Face); err != nil {
			return err
		}
	}
	return nil
}

func refuseHiddenStoredRefs(ctx context.Context, m *Manager, gate faceReadGate, d rowRefDelta) error {
	if gate == nil || len(d.before) == 0 {
		return nil
	}
	fams, err := lookupFamilies(ctx, m.deps.Store, d.before)
	if err != nil {
		return err
	}
	for _, id := range d.before {
		fam, ok := fams[id]
		if !ok {
			continue
		}
		readable, err := familyReadable(ctx, gate, fam)
		if err != nil {
			return err
		}
		if !readable {
			return &acl.ForbiddenError{Decision: acl.Decision{
				Reason:   fmt.Sprintf("%s holds references you cannot read", d.ref.Property),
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
	for _, id := range d.add {
		fam, ok := fams[id]
		readable := ok
		if ok && gate != nil {
			if readable, err = familyReadable(ctx, gate, fam); err != nil {
				return err
			}
		}
		switch {
		case !readable:
			return rowRefInvalid(d.ref, fmt.Sprintf("no entity %q", id))
		case fam.typ != d.ref.Target:
			return rowRefInvalid(d.ref, fmt.Sprintf("%q is not a %s", id, d.ref.Target))
		}
	}
	return nil
}

func familyReadable(ctx context.Context, gate faceReadGate, fam entityFamily) (bool, error) {
	for _, face := range fam.faces {
		ok, err := gate.PermitsReadFace(ctx, fam.typ, fam.id, face)
		if err != nil {
			return false, fmt.Errorf("read gate for %s: %w", entity.FormatStateRef(fam.id, face), err)
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func rowRefInvalid(ref metamodel.RowRef, msg string) error {
	return newValidationError([]*metamodel.ValidationError{{
		Type:     metamodel.ValidationErrorInvalidValue,
		Property: ref.Property,
		Message:  fmt.Sprintf("%s: %s", ref.Property, msg),
	}})
}

// syncRowRefs writes the edges a committed write of e changed: one edge of
// the ref's relation to each added id, and no edge to an id the value no
// longer holds. The writes go through [Manager.CreateRelation] and
// [Manager.DeleteRelation], so they are authorized and audited like any
// relation write. They are not in the entity's transaction; an edge that
// already exists or is already gone is not an error, so a retry repairs a
// partial sync.
func syncRowRefs(ctx context.Context, m *Manager, e, old *entity.Entity) error {
	var before map[string]any
	if old != nil {
		before = old.Properties
	}
	var errs []error
	for _, d := range rowRefDeltas(m.deps.Meta, e.Type, before, e.Properties) {
		tail := relationTail(m, d.ref.Relation, e.Face)
		for _, id := range d.add {
			key := entity.RelationKey{From: e.ID, FromFace: tail, Type: d.ref.Relation, To: id}
			if _, err := m.CreateRelation(ctx, key, entity.RelationOptions{}); err != nil &&
				!errors.Is(err, ErrRelationAlreadyExists) {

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
