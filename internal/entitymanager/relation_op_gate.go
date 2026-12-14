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

// This file asks the `relations:` rules of acl.yaml on every edge a
// [FieldGated] handle adds or removes for its caller (TKT-ZNS7V8). Edges no
// caller names are not asked about: trigger outputs, cascades, the edges of
// a deleted entity, edges a scope clears, and edges a type conversion moves.

// everyRowReader answers from the policy alone whether the caller reads
// every row of a face. [*acl.Declarative] implements it. An ACL with a read
// gate but without this answer counts every face it did not show as hidden.
type everyRowReader interface {
	ReadsEveryRow(ctx context.Context, entityType string, face entity.Face) (bool, error)
}

var _ everyRowReader = (*acl.Declarative)(nil)

// relationSources returns what the relation gates judge for the edge at key,
// by the rule of the data-entry API. A named tail, and the source of a
// faceless type, is judged on its row. An edge of a whole faced entity is
// judged on each face the caller can read, and once for a face they may not.
// A source the caller cannot read at all, which only a renumber of other
// sources' edges reaches, is judged as a hidden face.
//
// writing is the source row the operation is about to store, judged in place
// of the stored row at its face. Nil: accepted, for a source that is not
// being written. No source row gives no judgement; the write's own lookup
// reports a missing source.
func relationSources(
	ctx context.Context, m *Manager, key entity.RelationKey, writing *entity.Entity,
) ([]acl.EdgeSource, error) {
	if !key.FromFace.IsImplicit() {
		return tailSource(ctx, m, entity.Ref{ID: key.From, Face: key.FromFace}, writing)
	}
	if writing != nil && len(metamodel.FaceOrderOf(m.deps.Meta, writing.Type)) == 0 {
		return []acl.EdgeSource{{Row: writing}}, nil
	}
	family, rows, err := sourceRows(ctx, m, key.From)
	if err != nil {
		return nil, err
	}
	if writing != nil {
		rows = slices.DeleteFunc(rows, func(e *entity.Entity) bool { return e.Face == writing.Face })
		rows = append([]*entity.Entity{writing}, rows...)
	}
	if len(rows) == 0 && len(family) > 0 {
		return []acl.EdgeSource{{Row: family[0], HiddenFace: true}}, nil
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return sourcesOfRows(ctx, m, rows)
}

// sourcesOfRows judges an edge of a whole entity on rows, the rows the caller
// reads, and once for a face they may not read. rows is not empty.
func sourcesOfRows(ctx context.Context, m *Manager, rows []*entity.Entity) ([]acl.EdgeSource, error) {
	out := make([]acl.EdgeSource, 0, len(rows)+1)
	for _, e := range rows {
		out = append(out, acl.EdgeSource{Row: e})
	}
	hidden, err := mayHideFace(ctx, m, rows)
	if err != nil {
		return nil, err
	}
	if hidden {
		out = append(out, acl.EdgeSource{Row: rows[0], HiddenFace: true})
	}
	return out, nil
}

func tailSource(ctx context.Context, m *Manager, ref entity.Ref, writing *entity.Entity) ([]acl.EdgeSource, error) {
	if writing != nil {
		return []acl.EdgeSource{{Row: writing}}, nil
	}
	row, err := relationReader(ctx, m).GetEntity(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read relation source: %w", err)
	}
	readable, err := readableRows(ctx, faceGateOf(m), []*entity.Entity{row})
	if err != nil {
		return nil, err
	}
	return []acl.EdgeSource{{Row: row, HiddenFace: len(readable) == 0}}, nil
}

// sourceRows returns the stored rows of id, and those the caller can read. A
// blank id, an entity that has none yet, has no rows.
func sourceRows(ctx context.Context, m *Manager, id string) (family, readable []*entity.Entity, err error) {
	if id == "" {
		return nil, nil, nil
	}
	family, err = familyRows(ctx, relationReader(ctx, m), id)
	if err != nil {
		return nil, nil, fmt.Errorf("read relation source: %w", err)
	}
	readable, err = readableRows(ctx, faceGateOf(m), family)
	return family, readable, err
}

// mayHideFace reports whether the type of rows declares a face that is not
// among them and that the caller does not read on every row. The answer is
// the same whether or not such a face is stored. rows is not empty.
func mayHideFace(ctx context.Context, m *Manager, rows []*entity.Entity) (bool, error) {
	typ := rows[0].Type
	for _, name := range metamodel.FaceOrderOf(m.deps.Meta, typ) {
		face := entity.Face(name)
		if slices.ContainsFunc(rows, func(e *entity.Entity) bool { return e.Face == face }) {
			continue
		}
		if all, err := readsEveryRow(ctx, m, typ, face); err != nil || !all {
			return err == nil, err
		}
	}
	return false, nil
}

// readsEveryRow reports whether the caller reads every row of typ on face,
// whatever it holds. Without a read gate they do.
func readsEveryRow(ctx context.Context, m *Manager, typ string, face entity.Face) (bool, error) {
	if faceGateOf(m) == nil {
		return true, nil
	}
	policy, ok := m.deps.ACL.(everyRowReader)
	if !ok {
		return false, nil
	}
	all, err := policy.ReadsEveryRow(ctx, typ, face)
	if err != nil {
		return false, fmt.Errorf("read gate: %w", err)
	}
	return all, nil
}

// relationReader is [endpointReader] for whole rows.
func relationReader(ctx context.Context, m *Manager) store.Store {
	if view := store.TxView(ctx); view != nil {
		return view
	}
	return m.deps.Store
}

// checkRelationCreate refuses adding the edge at key when the caller's
// `relations:` rules do, and records the refusal as a denied write. writing
// is as in [relationSources]. It runs after the ACL and the read gate of
// both ends, so a refusal never confirms a hidden entity. A handle that is
// not field-gated is not asked.
func checkRelationCreate(ctx context.Context, m *Manager, key entity.RelationKey, writing *entity.Entity) error {
	return checkRelationOp(ctx, m, key, acl.OpCreate, writing)
}

// checkRelationRemove is [checkRelationCreate] for removing the edge at key.
func checkRelationRemove(ctx context.Context, m *Manager, key entity.RelationKey, writing *entity.Entity) error {
	return checkRelationOp(ctx, m, key, acl.OpDelete, writing)
}

func checkRelationOp(
	ctx context.Context, m *Manager, key entity.RelationKey, op acl.Op, writing *entity.Entity,
) error {
	if !fieldGated(m) {
		return nil
	}
	sources, err := relationSources(ctx, m, key, writing)
	if err != nil {
		return err
	}
	return judgeRelationOp(ctx, m, sources, key.Type, op)
}

func judgeRelationOp(
	ctx context.Context, m *Manager, sources []acl.EdgeSource, relType string, op acl.Op,
) error {
	for _, src := range sources {
		if d := m.deps.FieldGate.CheckRelationOp(ctx, src, relType, op); d != nil {
			return recordFieldDenial(ctx, m, src.Row, d)
		}
	}
	return nil
}

// checkStoredRelationRemove is [checkRelationRemove] for an edge that must
// be stored: a missing one is [store.ErrNotFound] before any rule is asked,
// so removing an edge twice answers the same as without the gate.
func checkStoredRelationRemove(ctx context.Context, m *Manager, key entity.RelationKey) error {
	if !fieldGated(m) {
		return nil
	}
	if _, err := relationReader(ctx, m).GetRelation(ctx, key); err != nil {
		return err
	}
	return checkRelationRemove(ctx, m, key, nil)
}

// checkAbsentRelationCreate is [checkRelationCreate] for an edge that must
// not be stored yet: a stored one is [ErrRelationAlreadyExists] before any
// rule is asked, as it is in [Manager.CreateRelation].
func checkAbsentRelationCreate(ctx context.Context, m *Manager, key entity.RelationKey) error {
	if !fieldGated(m) {
		return nil
	}
	_, err := relationReader(ctx, m).GetRelation(ctx, key)
	switch {
	case err == nil:
		return fmt.Errorf("%w: %s --%s--> %s", ErrRelationAlreadyExists,
			entity.FormatStateRef(key.From, key.FromFace), key.Type, key.To)
	case !errors.Is(err, store.ErrNotFound):
		return err
	}
	return checkRelationCreate(ctx, m, key, nil)
}

// withoutFieldGate is m without its field gate. It keeps everything else,
// unlike the handle a cascade writes through.
func withoutFieldGate(m *Manager) *Manager {
	if !m.fieldGate {
		return m
	}
	c := *m
	c.fieldGate = false
	return &c
}
