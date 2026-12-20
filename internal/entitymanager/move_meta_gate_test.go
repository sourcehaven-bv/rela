package entitymanager_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

var errMoveMetaDenied = errors.New("relation meta write denied")

// sourceMetaGate refuses a relation meta write of denyKey on an edge whose
// source is in denySources, and records every source it judged.
type sourceMetaGate struct {
	recordingGate
	denyKey     string
	denySources map[string]bool
	judged      []string
}

func (g *sourceMetaGate) CheckRelationMetaWrite(
	_ context.Context, source acl.EdgeSource, _ string, set map[string]any, unset []string,
) error {
	g.judged = append(g.judged, source.Row.ID)
	if !g.denySources[source.Row.ID] {
		return nil
	}
	if _, ok := set[g.denyKey]; ok || slices.Contains(unset, g.denyKey) {
		return errMoveMetaDenied
	}
	return nil
}

// TestMoveRelation_FieldGateJudgesOrderKey pins BUG-FQZ5Q1L: a position
// move on a field-gated handle asks the relation meta gate about the order
// key it writes, for the moved edge's source and, on the incoming side, for
// every other source whose edge the move may rewrite. A refusal writes
// nothing; a move the gate allows swaps the two edges.
func TestMoveRelation_FieldGateJudgesOrderKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	outgoing := []entity.RelationKey{
		{From: "TASK-1", Type: "precedes", To: "TASK-2"},
		{From: "TASK-1", Type: "precedes", To: "TASK-3"},
	}
	incoming := []entity.RelationKey{
		{From: "TASK-1", Type: "precedes", To: "TASK-3"},
		{From: "TASK-2", Type: "precedes", To: "TASK-3"},
	}

	tests := []struct {
		name      string
		incoming  bool
		prop      string
		edges     []entity.RelationKey
		denied    string
		wantJudge []string
	}{
		{
			name: "outgoing move refused for the moved edge's source", prop: metamodel.OrderPropertyOut,
			edges: outgoing, denied: "TASK-1", wantJudge: []string{"TASK-1"},
		},
		{
			name: "incoming move refused for a sibling's source", incoming: true, prop: metamodel.OrderPropertyIn,
			edges: incoming, denied: "TASK-2", wantJudge: []string{"TASK-1", "TASK-2"},
		},
		{
			name: "outgoing move the gate allows", prop: metamodel.OrderPropertyOut,
			edges: outgoing, wantJudge: []string{"TASK-1"},
		},
		{
			name: "incoming move the gate allows", incoming: true, prop: metamodel.OrderPropertyIn,
			edges: incoming, wantJudge: []string{"TASK-1", "TASK-2"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gate := &sourceMetaGate{denyKey: tc.prop, denySources: map[string]bool{tc.denied: true}}
			mgr, st := newPatchManager(t, gate)
			for _, id := range []string{"TASK-1", "TASK-2", "TASK-3"} {
				task := entity.New(id, "task")
				task.Properties = map[string]any{"title": id}
				if err := st.CreateEntity(ctx, task); err != nil {
					t.Fatalf("seed %s: %v", id, err)
				}
			}
			for i, key := range tc.edges {
				props := map[string]any{tc.prop: float64(i + 1)}
				if _, err := st.CreateRelation(ctx, key, &store.RelationData{Properties: props}); err != nil {
					t.Fatalf("seed edge %v: %v", key, err)
				}
			}

			_, err := mgr.UpdateRelation(ctx, tc.edges[0], entity.RelationOptions{
				Position: &entity.OrderPosition{Step: 1, Incoming: tc.incoming},
			})
			refused := tc.denied != ""
			switch {
			case refused && !errors.Is(err, errMoveMetaDenied):
				t.Fatalf("move err = %v, want the gate's refusal", err)
			case !refused && err != nil:
				t.Fatalf("move: %v", err)
			}
			if !slices.Equal(gate.judged, tc.wantJudge) {
				t.Errorf("gate judged %v, want %v", gate.judged, tc.wantJudge)
			}

			first, err := st.GetRelation(ctx, tc.edges[0])
			if err != nil {
				t.Fatalf("get %v: %v", tc.edges[0], err)
			}
			second, err := st.GetRelation(ctx, tc.edges[1])
			if err != nil {
				t.Fatalf("get %v: %v", tc.edges[1], err)
			}
			before := first.Properties[tc.prop].(float64) < second.Properties[tc.prop].(float64)
			if before != refused {
				t.Errorf("%s: moved edge %v, sibling %v; refused=%v", tc.prop,
					first.Properties[tc.prop], second.Properties[tc.prop], refused)
			}
		})
	}
}

// TestRenumberAfterUpdate_FieldGateJudgesSiblingSources pins the renumber
// half of BUG-FQZ5Q1L and BUG-T0MFVJG: an explicit incoming order write that
// collapses the gap renumbers every edge into the target, which rewrites
// other sources' order values as a move's densify does. On a field-gated
// handle each of those sources must pass the gate for the order key, or the
// write is refused and nothing changes.
func TestRenumberAfterUpdate_FieldGateJudgesSiblingSources(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prop := metamodel.OrderPropertyIn
	mine := entity.RelationKey{From: "TASK-1", Type: "precedes", To: "TASK-3"}
	theirs := entity.RelationKey{From: "TASK-2", Type: "precedes", To: "TASK-3"}

	for _, deny := range []bool{true, false} {
		t.Run(map[bool]string{true: "sibling source refuses", false: "sibling source allows"}[deny], func(t *testing.T) {
			t.Parallel()
			gate := &sourceMetaGate{denyKey: prop, denySources: map[string]bool{"TASK-2": deny}}
			mgr, st := newPatchManager(t, gate)
			for _, id := range []string{"TASK-1", "TASK-2", "TASK-3"} {
				task := entity.New(id, "task")
				task.Properties = map[string]any{"title": id}
				if err := st.CreateEntity(ctx, task); err != nil {
					t.Fatalf("seed %s: %v", id, err)
				}
			}
			for i, key := range []entity.RelationKey{mine, theirs} {
				props := map[string]any{prop: float64(i + 1)}
				if _, err := st.CreateRelation(ctx, key, &store.RelationData{Properties: props}); err != nil {
					t.Fatalf("seed edge %v: %v", key, err)
				}
			}

			collapsed := 2 + entitymanager.OrderCollapseThreshold/2
			_, err := mgr.UpdateRelation(ctx, mine, entity.RelationOptions{
				Properties: map[string]any{prop: collapsed},
			})
			switch {
			case deny && !errors.Is(err, errMoveMetaDenied):
				t.Fatalf("UpdateRelation err = %v, want the gate's refusal", err)
			case !deny && err != nil:
				t.Fatalf("UpdateRelation: %v", err)
			}
			got := map[entity.RelationKey]any{}
			for _, key := range []entity.RelationKey{mine, theirs} {
				rel, err := st.GetRelation(ctx, key)
				if err != nil {
					t.Fatalf("get %v: %v", key, err)
				}
				got[key] = rel.Properties[prop]
			}
			want := map[entity.RelationKey]any{mine: 1.0, theirs: 2.0}
			if !deny {
				want = map[entity.RelationKey]any{theirs: 1.0, mine: 2.0}
			}
			if !maps.Equal(got, want) {
				t.Errorf("order values = %v, want %v", got, want)
			}
		})
	}
}

// TestRenumberAfterUpdate_DataEntryHandleJudgesOrderKey pins that the
// manager alone decides the renumber after an explicit order write
// (BUG-T0MFVJG). On the handle the data-entry API writes through, which is
// not field-gated, a collapsing write is still refused when a sibling's
// source may not write the order key, and no value changes. A handler's own
// check may run on an older read, so it cannot be the only guard.
func TestRenumberAfterUpdate_DataEntryHandleJudgesOrderKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prop := metamodel.OrderPropertyIn
	mine := entity.RelationKey{From: "TASK-1", Type: "precedes", To: "TASK-3"}
	theirs := entity.RelationKey{From: "TASK-2", Type: "precedes", To: "TASK-3"}
	gate := &sourceMetaGate{denyKey: prop, denySources: map[string]bool{"TASK-2": true}}
	st := memstore.New()
	mgr := newUngatedPatchManager(t, gate, st)
	for _, id := range []string{"TASK-1", "TASK-2", "TASK-3"} {
		task := entity.New(id, "task")
		task.Properties = map[string]any{"title": id}
		if err := st.CreateEntity(ctx, task); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	for i, key := range []entity.RelationKey{mine, theirs} {
		props := map[string]any{prop: float64(i + 1)}
		if _, err := st.CreateRelation(ctx, key, &store.RelationData{Properties: props}); err != nil {
			t.Fatalf("seed edge %v: %v", key, err)
		}
	}

	_, err := mgr.UpdateRelation(ctx, mine, entity.RelationOptions{
		Properties: map[string]any{prop: 2 + entitymanager.OrderCollapseThreshold/2},
	})
	if !errors.Is(err, errMoveMetaDenied) {
		t.Fatalf("UpdateRelation err = %v, want the gate's refusal", err)
	}
	got := map[entity.RelationKey]any{}
	for _, key := range []entity.RelationKey{mine, theirs} {
		rel, err := st.GetRelation(ctx, key)
		if err != nil {
			t.Fatalf("get %v: %v", key, err)
		}
		got[key] = rel.Properties[prop]
	}
	if want := (map[entity.RelationKey]any{mine: 1.0, theirs: 2.0}); !maps.Equal(got, want) {
		t.Errorf("order values = %v, want %v untouched", got, want)
	}
}

// TestMoveRelation_DataEntryHandleJudgesOrderKey pins that the manager alone
// decides a move's order key (BUG-T0MFVJG). On the handle the data-entry API
// writes through, which is not field-gated, an incoming move is refused when
// a sibling's source may not write the order key, and no value changes. A
// handler's own check may run on an older read, so it cannot be the only
// guard.
func TestMoveRelation_DataEntryHandleJudgesOrderKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prop := metamodel.OrderPropertyIn
	mine := entity.RelationKey{From: "TASK-1", Type: "precedes", To: "TASK-3"}
	theirs := entity.RelationKey{From: "TASK-2", Type: "precedes", To: "TASK-3"}
	gate := &sourceMetaGate{denyKey: prop, denySources: map[string]bool{"TASK-2": true}}
	st := memstore.New()
	mgr := newUngatedPatchManager(t, gate, st)
	for _, id := range []string{"TASK-1", "TASK-2", "TASK-3"} {
		task := entity.New(id, "task")
		task.Properties = map[string]any{"title": id}
		if err := st.CreateEntity(ctx, task); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	for i, key := range []entity.RelationKey{mine, theirs} {
		props := map[string]any{prop: float64(i + 1)}
		if _, err := st.CreateRelation(ctx, key, &store.RelationData{Properties: props}); err != nil {
			t.Fatalf("seed edge %v: %v", key, err)
		}
	}

	_, err := mgr.UpdateRelation(ctx, mine, entity.RelationOptions{
		Position: &entity.OrderPosition{Step: 1, Incoming: true},
	})
	if !errors.Is(err, errMoveMetaDenied) {
		t.Fatalf("move err = %v, want the gate's refusal", err)
	}
	got := map[entity.RelationKey]any{}
	for _, key := range []entity.RelationKey{mine, theirs} {
		rel, err := st.GetRelation(ctx, key)
		if err != nil {
			t.Fatalf("get %v: %v", key, err)
		}
		got[key] = rel.Properties[prop]
	}
	if want := (map[entity.RelationKey]any{mine: 1.0, theirs: 2.0}); !maps.Equal(got, want) {
		t.Errorf("order values = %v, want %v untouched", got, want)
	}
}
