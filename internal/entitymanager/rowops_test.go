package entitymanager_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

func linesOf(t *testing.T, e *entity.Entity) []map[string]any {
	t.Helper()
	rows, ok := metamodel.RowsOf(e.Properties["lines"])
	if !ok {
		t.Fatalf("lines = %#v, not rows", e.Properties["lines"])
	}
	return rows
}

func itemsOf(t *testing.T, e *entity.Entity) []string {
	t.Helper()
	var out []string
	for _, r := range linesOf(t, e) {
		out = append(out, fmt.Sprint(r["item"]))
	}
	return out
}

func TestRowOps(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mgr, st := newPatchManager(t, nil)
	seedTask(t, st, "TASK-1", map[string]any{
		"title": "t",
		"lines": []any{
			map[string]any{"key": "a", "item": "apple", "qty": 1},
			map[string]any{"key": "b", "item": "pear", "qty": 2},
		},
	}, "")
	patch := func(ops ...entity.RowOp) error {
		_, err := mgr.PatchEntity(ctx, "TASK-1", entity.Patch{Rows: map[string][]entity.RowOp{"lines": ops}})
		return err
	}

	if err := patch(entity.RowOp{Op: entity.RowUpdate, Key: "b", Values: map[string]any{"qty": 5}}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := patch(entity.RowOp{Op: entity.RowInsert, Key: "c", Before: "b", Values: map[string]any{"item": "fig"}}); err != nil {
		t.Fatalf("insert before: %v", err)
	}
	if err := patch(entity.RowOp{Op: entity.RowInsert, Values: map[string]any{"item": "kiwi"}}); err != nil {
		t.Fatalf("insert end: %v", err)
	}
	if err := patch(entity.RowOp{Op: entity.RowRemove, Key: "a"}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	got := mustGet(t, st, "TASK-1")
	if want := []string{"fig", "pear", "kiwi"}; fmt.Sprint(itemsOf(t, got)) != fmt.Sprint(want) {
		t.Fatalf("items = %v, want %v", itemsOf(t, got), want)
	}
	rows := linesOf(t, got)
	if fmt.Sprint(rows[1]["qty"]) != "5" || rows[1]["key"] != "b" {
		t.Errorf("updated row = %v", rows[1])
	}
	if k, _ := rows[2]["key"].(string); !metamodel.ValidRowKey(k) {
		t.Errorf("inserted row got key %q", k)
	}
	if got.Properties["title"] != "t" {
		t.Errorf("title changed: %v", got.Properties["title"])
	}

	for _, tc := range []struct {
		name  string
		patch entity.Patch
	}{
		{"update missing key", entity.Patch{Rows: map[string][]entity.RowOp{"lines": {{Op: entity.RowUpdate, Key: "zz"}}}}},
		{"remove missing key", entity.Patch{Rows: map[string][]entity.RowOp{"lines": {{Op: entity.RowRemove, Key: "a"}}}}},
		{"insert taken key", entity.Patch{Rows: map[string][]entity.RowOp{"lines": {{Op: entity.RowInsert, Key: "b"}}}}},
		{"insert bad key", entity.Patch{Rows: map[string][]entity.RowOp{"lines": {{Op: entity.RowInsert, Key: "a b"}}}}},
		{"insert before missing", entity.Patch{Rows: map[string][]entity.RowOp{"lines": {{Op: entity.RowInsert, Before: "q"}}}}},
		{"values name key", entity.Patch{Rows: map[string][]entity.RowOp{"lines": {
			{Op: entity.RowUpdate, Key: "b", Values: map[string]any{"key": "x"}}}}}},
		{"unknown op", entity.Patch{Rows: map[string][]entity.RowOp{"lines": {{Op: "move", Key: "b"}}}}},
		{"not a rows property", entity.Patch{Rows: map[string][]entity.RowOp{"title": {{Op: entity.RowRemove, Key: "b"}}}}},
		{"also set", entity.Patch{Properties: map[string]any{"lines": []any{}},
			Rows: map[string][]entity.RowOp{"lines": {{Op: entity.RowRemove, Key: "b"}}}}},
		{"too many ops", entity.Patch{Rows: map[string][]entity.RowOp{"lines": tooManyOps()}}},
		{"also unset", entity.Patch{MetaUnset: []string{"lines"},
			Rows: map[string][]entity.RowOp{"lines": {{Op: entity.RowRemove, Key: "b"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := mgr.PatchEntity(ctx, "TASK-1", tc.patch); !errors.Is(err, entitymanager.ErrRowOp) {
				t.Fatalf("err = %v, want ErrRowOp", err)
			}
		})
	}
	t.Cleanup(func() {
		if fmt.Sprint(itemsOf(t, mustGet(t, st, "TASK-1"))) != "[fig pear kiwi]" {
			t.Errorf("a refused op changed the value")
		}
	})
}

func TestRowOps_MaxStillEnforced(t *testing.T) {
	t.Parallel()
	mgr, st := newPatchManager(t, nil)
	seedTask(t, st, "TASK-1", map[string]any{"title": "t"}, "")
	ops := make([]entity.RowOp, 6)
	for i := range ops {
		ops[i] = entity.RowOp{Op: entity.RowInsert, Values: map[string]any{"item": "x"}}
	}
	_, err := mgr.PatchEntity(context.Background(), "TASK-1", entity.Patch{Rows: map[string][]entity.RowOp{"lines": ops}})
	if err == nil {
		t.Fatal("six rows on max 5 was accepted")
	}
}

func TestRowOps_FieldGateRefuses(t *testing.T) {
	t.Parallel()
	gate := &recordingGate{denied: map[string]bool{"lines": true}}
	mgr, st := newPatchManager(t, gate)
	seedTask(t, st, "TASK-1", map[string]any{"title": "t", "lines": []any{map[string]any{"key": "a", "item": "x"}}}, "")
	_, err := mgr.PatchEntity(context.Background(), "TASK-1", entity.Patch{
		Rows: map[string][]entity.RowOp{"lines": {{Op: entity.RowRemove, Key: "a"}}},
	})
	if err == nil {
		t.Fatal("row op on a write-denied property was accepted")
	}
	_, err = mgr.PatchEntity(context.Background(), "TASK-1", entity.Patch{
		Rows: map[string][]entity.RowOp{"lines": {{Op: entity.RowRemove, Key: "absent"}}},
	})
	if err == nil || errors.Is(err, entitymanager.ErrRowOp) {
		t.Fatalf("denied op on an absent key = %v, want the field-gate denial", err)
	}
	if len(linesOf(t, mustGet(t, st, "TASK-1"))) != 1 {
		t.Error("denied row op changed the value")
	}
}

func TestRowKeys_AssignedOnChangeOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mgr, st := newPatchManager(t, nil)
	created := entity.New("TASK-1", "task")
	created.Properties = map[string]any{"lines": []any{map[string]any{"item": "a"}}}
	if _, err := mgr.CreateEntity(ctx, created, entity.CreateOptions{ID: "TASK-1"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	k, _ := linesOf(t, mustGet(t, st, "TASK-1"))[0]["key"].(string)
	if !metamodel.ValidRowKey(k) {
		t.Fatalf("create gave no key: %q", k)
	}

	seedTask(t, st, "TASK-2", map[string]any{"title": "t", "lines": []any{map[string]any{"item": "a"}}}, "")
	if _, err := mgr.PatchEntity(ctx, "TASK-2", entity.Patch{Properties: map[string]any{"title": "u"}}); err != nil {
		t.Fatalf("patch title: %v", err)
	}
	if _, has := linesOf(t, mustGet(t, st, "TASK-2"))[0]["key"]; has {
		t.Error("an unchanged rows value was rewritten with keys")
	}
	if _, err := mgr.PatchEntity(ctx, "TASK-2", entity.Patch{Properties: map[string]any{
		"lines": []any{map[string]any{"item": "b"}},
	}}); err != nil {
		t.Fatalf("patch lines: %v", err)
	}
	if _, has := linesOf(t, mustGet(t, st, "TASK-2"))[0]["key"]; !has {
		t.Error("a changed rows value got no keys")
	}
}

// TestRowOps_ConcurrentDifferentRows pins the point of row ops: two writers
// that change different rows at the same time both land.
func TestRowOps_ConcurrentDifferentRows(t *testing.T) {
	t.Parallel()
	mgr, st := newPatchManager(t, nil)
	seedTask(t, st, "TASK-1", map[string]any{"title": "t", "lines": []any{
		map[string]any{"key": "a", "qty": 0}, map[string]any{"key": "b", "qty": 0},
		map[string]any{"key": "c", "qty": 0}, map[string]any{"key": "d", "qty": 0},
	}}, "")
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for _, k := range []string{"a", "b", "c", "d"} {
		wg.Go(func() {
			_, err := mgr.PatchEntity(context.Background(), "TASK-1", entity.Patch{
				Rows: map[string][]entity.RowOp{"lines": {{Op: entity.RowUpdate, Key: k, Values: map[string]any{"qty": 7}}}},
			})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("patch: %v", err)
		}
	}
	for _, r := range linesOf(t, mustGet(t, st, "TASK-1")) {
		if fmt.Sprint(r["qty"]) != "7" {
			t.Errorf("row %v lost its update", r["key"])
		}
	}
}

func tooManyOps() []entity.RowOp {
	ops := make([]entity.RowOp, 2*metamodel.RowsMaxLimit+1)
	for i := range ops {
		ops[i] = entity.RowOp{Op: entity.RowRemove, Key: "x"}
	}
	return ops
}

// TestRowOps_GrantPathRechecksFieldGate pins that row ops written through an
// UpdateGrant (the data-entry path, whose manager is not field-gated) are
// judged by the field gate on the row each attempt reads, since such a patch
// is not pinned to the version the handler checked.
func TestRowOps_GrantPathRechecksFieldGate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	gate := &recordingGate{denied: map[string]bool{"lines": true}}
	st := memstore.New()
	mgr := newUngatedPatchManager(t, gate, st)
	seedTask(t, st, "TASK-1", map[string]any{"title": "t", "lines": []any{map[string]any{"key": "a", "item": "x"}}}, "")
	grant, err := mgr.AuthorizeUpdate(ctx, mustGet(t, st, "TASK-1"))
	if err != nil {
		t.Fatalf("AuthorizeUpdate: %v", err)
	}
	_, err = grant.PatchEntity(ctx, "TASK-1", entity.Patch{
		Rows: map[string][]entity.RowOp{"lines": {{Op: entity.RowRemove, Key: "a"}}},
	})
	if err == nil {
		t.Fatal("row op through a grant on a write-denied property was accepted")
	}
	if len(linesOf(t, mustGet(t, st, "TASK-1"))) != 1 {
		t.Error("denied row op changed the value")
	}
}

func TestRowKeys_UnhashableKeyRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mgr, st := newPatchManager(t, nil)
	seedTask(t, st, "TASK-1", map[string]any{"title": "t"}, "")
	_, err := mgr.PatchEntity(ctx, "TASK-1", entity.Patch{Properties: map[string]any{
		"lines": []any{map[string]any{"key": []any{}}, map[string]any{"item": "a"}},
	}})
	if err == nil {
		t.Fatal("a row with a list key was accepted")
	}
}
