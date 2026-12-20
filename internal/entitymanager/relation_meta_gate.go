package entitymanager

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// checkRelationMetaWrite asks the [FieldWriteGate] whether the ctx principal
// may write the named meta keys of the relation at key, and records a
// refusal as a denied write. The gate judges the edge's [relationSources],
// as httpapi does (BUG-O8QP7GX). Only a [FieldGated] handle runs it.
//
// A plain function: Manager is at its method cap.
func checkRelationMetaWrite(
	ctx context.Context, m *Manager, key entity.RelationKey, set map[string]any, unset []string,
) error {
	row, denial, err := relationMetaDenial(ctx, m, key, set, unset)
	if err != nil || denial == nil {
		return err
	}
	return recordFieldDenial(ctx, m, row, denial)
}

// relationMetaDenial is [checkRelationMetaWrite] without the audit record:
// it returns the source row the gate refused and the refusal, or a store
// error. Both are nil when the write may proceed.
func relationMetaDenial(
	ctx context.Context, m *Manager, key entity.RelationKey, set map[string]any, unset []string,
) (row *entity.Entity, denial, err error) {
	if !fieldGated(m) {
		return nil, nil, nil
	}
	return relationMetaVerdict(ctx, m, key, set, unset)
}

// relationMetaVerdict is [relationMetaDenial] on any handle: it asks the
// gate whatever the handle, so a caller decides when the gate applies.
func relationMetaVerdict(
	ctx context.Context, m *Manager, key entity.RelationKey, set map[string]any, unset []string,
) (row *entity.Entity, denial, err error) {
	if len(set) == 0 && len(unset) == 0 {
		return nil, nil, nil
	}
	sources, err := relationSources(ctx, m, key, nil)
	if err != nil {
		return nil, nil, err
	}
	for _, src := range sources {
		d := m.deps.FieldGate.CheckRelationMetaWrite(ctx, src, key.Type, set, unset)
		if d != nil {
			return src.Row, d, nil
		}
	}
	return nil, nil, nil
}

// checkRelationMoveMeta is [checkOrderKeyMeta] for a move, on a
// [FieldGated] handle only: on the data-entry handle the position handler
// judges the order key (BUG-FQZ5Q1L).
func checkRelationMoveMeta(
	ctx context.Context, m *Manager, key entity.RelationKey, readable map[entity.RelationKey]bool, prop string,
) error {
	if !fieldGated(m) {
		return nil
	}
	return checkOrderKeyMeta(ctx, m, key, readable, prop)
}

// checkOrderKeyMeta asks the [FieldWriteGate] whether the caller may write
// the order key prop of the edges true in readable, the verdict of
// [readableOrderSiblings], and records a refusal as a denied write. It
// judges once per source tail, the edge at key's first. On the incoming side
// a reorder rewrites edges of other sources (BUG-T0MFVJG). It skips an
// elevated or cascade handle, whose writes skip the gate. It runs before the
// write's transaction, which writes only true edges.
func checkOrderKeyMeta(
	ctx context.Context, m *Manager, key entity.RelationKey, readable map[entity.RelationKey]bool, prop string,
) error {
	if m.bypassACL || m.cascadeWrite {
		return nil
	}
	type tail struct {
		id   string
		face entity.Face
	}
	order := map[string]any{prop: 0.0}
	seen := map[tail]bool{}
	edges := []entity.RelationKey{key}
	for _, edge := range slices.SortedFunc(maps.Keys(readable), compareRelationKeys) {
		if readable[edge] {
			edges = append(edges, edge)
		}
	}
	for _, edge := range edges {
		t := tail{id: edge.From, face: edge.FromFace}
		if seen[t] {
			continue
		}
		seen[t] = true
		row, denial, err := relationMetaVerdict(ctx, m, edge, order, nil)
		if err != nil {
			return err
		}
		if denial != nil {
			return recordFieldDenial(ctx, m, row, denial)
		}
	}
	return nil
}

// compareRelationKeys orders keys by source, tail, type and target, so a
// refusal names the same edge on every run.
func compareRelationKeys(a, b entity.RelationKey) int {
	return cmp.Or(
		cmp.Compare(a.From, b.From), cmp.Compare(a.FromFace, b.FromFace),
		cmp.Compare(a.Type, b.Type), cmp.Compare(a.To, b.To),
	)
}

// checkRelationMetaUpdate is [checkRelationMetaWrite] for an update of the
// stored edge at key, and returns the options the update must write. A key
// sent with its stored value, or unset while absent, writes nothing and needs
// no grant, so it is dropped from the returned options: the write's own Tx
// reads the row again, and a dropped key cannot overwrite a change that
// landed between this check and that write. Only keys that passed the gate
// are written.
//
// A missing edge gates every key, so an edge created before the write's Tx
// still gets no unchecked key; the update's own lookup then reports a missing
// edge. Any other store error refuses the update.
func checkRelationMetaUpdate(
	ctx context.Context, m *Manager, key entity.RelationKey, opts entity.RelationOptions,
) (entity.RelationOptions, error) {
	if !fieldGated(m) || (len(opts.Properties) == 0 && len(opts.MetaUnset) == 0) {
		return opts, nil
	}
	stored, err := m.deps.Store.GetRelation(ctx, key)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return opts, err
		}
		return opts, checkRelationMetaWrite(ctx, m, key, opts.Properties, opts.MetaUnset)
	}
	var unset []string
	for _, k := range opts.MetaUnset {
		if _, ok := stored.Properties[k]; ok {
			unset = append(unset, k)
		}
	}
	changed := ChangedRelationMeta(opts.Properties, stored.Properties)
	if err := checkRelationMetaWrite(ctx, m, key, changed, unset); err != nil {
		return opts, err
	}
	opts.Properties, opts.MetaUnset = changed, unset
	return opts, nil
}

// ChangedRelationMeta returns the keys of meta whose value differs from the
// stored edge's. A client that sends an edge's meta back unchanged writes
// nothing to those keys, so they need no meta grant. Values compare by
// their JSON form, because a decoded request and a stored edge may hold the
// same number in different Go types; a value that does not marshal counts
// as changed.
//
// Nil: meta and stored accepted (nil holds no keys); nil returned when no
// key changed.
func ChangedRelationMeta(meta, stored map[string]any) map[string]any {
	var out map[string]any
	for key, value := range meta {
		if old, ok := stored[key]; ok && sameJSON(value, old) {
			continue
		}
		if out == nil {
			out = make(map[string]any, len(meta))
		}
		out[key] = value
	}
	return out
}

func sameJSON(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}
