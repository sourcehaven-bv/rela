package transitions

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
)

// stubBinder answers every traversal with answer[rowID] and counts binds.
type stubBinder struct {
	answer map[string]bool
	err    error
	binds  int
	ids    []string
}

func (b *stubBinder) Bind(
	_ context.Context, _ string, ids []string, _ ...*predicate.Program,
) (func(string) predicate.TraversalFunc, error) {
	b.binds++
	b.ids = append(b.ids, ids...)
	if b.err != nil {
		return nil, b.err
	}
	return func(rowID string) predicate.TraversalFunc {
		return func(predicate.Value, predicate.TraversalSpec) (bool, error) { return b.answer[rowID], nil }
	}, nil
}

// relatedMeta shares one machine between ticket and task. Only ticket has the
// owned-by relation unless both is set.
func relatedMeta(both bool) *metamodel.Metamodel {
	from := []string{"ticket"}
	if both {
		from = append(from, "task")
	}
	status := metamodel.PropertyDef{Type: "work-status"}
	return &metamodel.Metamodel{
		Types: map[string]metamodel.CustomType{
			"work-status": {
				Values:  []string{"open", "done", "dropped"},
				Initial: "open",
				Transitions: []metamodel.TransitionDef{
					{From: "open", To: "done", When: "related(entity, 'owned-by')"},
					{From: "open", To: "dropped", When: "not related(entity, 'owned-by')"},
				},
			},
		},
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Properties: map[string]metamodel.PropertyDef{"status": status}},
			"task":   {Properties: map[string]metamodel.PropertyDef{"status": status}},
			"person": {},
		},
		Relations: map[string]metamodel.RelationDef{
			"owned-by": {From: from, To: []string{"person"}},
		},
	}
}

// A machine shared by two types is checked per (type, property): the path
// resolves from ticket but not from task.
func TestCompile_RelatedValidatedPerType(t *testing.T) {
	_, err := CompileTransitions(relatedMeta(false), WithTransitionTraversals(&stubBinder{}))
	if err == nil || !strings.Contains(err.Error(), `entity "task"`) || strings.Contains(err.Error(), `entity "ticket"`) {
		t.Fatalf("err = %v, want a problem for task only", err)
	}
	if _, err := CompileTransitions(relatedMeta(true), WithTransitionTraversals(&stubBinder{})); err != nil {
		t.Fatalf("both types have the relation: %v", err)
	}
}

func TestCompile_RelatedWithoutBinderRefused(t *testing.T) {
	if _, err := CompileTransitions(relatedMeta(true)); err == nil {
		t.Fatal("want a compile problem when no binder answers related()")
	}
}

func TestEnforceUpdate_Related(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		owned   bool
		to      string
		wantErr error
	}{
		{"owned can close", true, "done", nil},
		{"unowned cannot close", false, "done", ErrPreconditionFailed},
		{"unowned can drop", false, "dropped", nil},
		{"owned cannot drop", true, "dropped", ErrPreconditionFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &stubBinder{answer: map[string]bool{"T-1": tc.owned}}
			set, err := CompileTransitions(relatedMeta(true), WithTransitionTraversals(b))
			if err != nil {
				t.Fatal(err)
			}
			err = set.EnforceUpdate(ctx, ent("T-1", "ticket", "open"), ent("T-1", "ticket", tc.to), inertGuard{}, nil)
			if !errors.Is(err, tc.wantErr) && (tc.wantErr != nil || err != nil) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if b.binds != 1 {
				t.Fatalf("binds = %d, want 1", b.binds)
			}
		})
	}
}

// A failed bind fails the precondition; it must not read as "not related",
// which would pass the negated edge. The bind error's text stays off the
// refusal, which an API client sees.
func TestEnforceUpdate_RelatedBindErrorFailsClosed(t *testing.T) {
	b := &stubBinder{err: errors.New("store down")}
	set, err := CompileTransitions(relatedMeta(true), WithTransitionTraversals(b))
	if err != nil {
		t.Fatal(err)
	}
	err = set.EnforceUpdate(context.Background(), ent("T-1", "ticket", "open"), ent("T-1", "ticket", "dropped"),
		inertGuard{}, nil)
	if !errors.Is(err, ErrPreconditionFailed) || strings.Contains(err.Error(), "store down") {
		t.Fatalf("err = %v, want a precondition failure without the bind error's text", err)
	}
}

// A row on a named face gets its id's answer (TKT-1TVR82B), on enforcement
// and on a primed page alike. The page asks for each id once.
func TestRelatedOnNamedFace(t *testing.T) {
	onFace := func(e *entity.Entity, face string) *entity.Entity {
		e.Face = entity.Face(face)
		return e
	}
	for _, tc := range []struct {
		name    string
		owned   bool
		to      string
		wantErr error
	}{
		{"owned can close", true, "done", nil},
		{"unowned cannot close", false, "done", ErrPreconditionFailed},
		{"unowned can drop", false, "dropped", nil},
		{"owned cannot drop", true, "dropped", ErrPreconditionFailed},
	} {
		t.Run("enforce/"+tc.name, func(t *testing.T) {
			b := &stubBinder{answer: map[string]bool{"T-1": tc.owned}}
			set, err := CompileTransitions(relatedMeta(true), WithTransitionTraversals(b))
			if err != nil {
				t.Fatal(err)
			}
			err = set.EnforceUpdate(context.Background(), onFace(ent("T-1", "ticket", "open"), "en"),
				onFace(ent("T-1", "ticket", tc.to), "en"), inertGuard{}, nil)
			if !errors.Is(err, tc.wantErr) && (tc.wantErr != nil || err != nil) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
	t.Run("primed page", func(t *testing.T) {
		b := &stubBinder{answer: map[string]bool{"T-1": true}}
		set, err := CompileTransitions(relatedMeta(true), WithTransitionTraversals(b))
		if err != nil {
			t.Fatal(err)
		}
		rows := []*entity.Entity{onFace(ent("T-1", "ticket", "open"), "en"),
			onFace(ent("T-1", "ticket", "open"), "nl"), onFace(ent("T-2", "ticket", "open"), "en")}
		ctx := set.PrimeTraversals(context.Background(), rows, nil)
		for _, e := range rows {
			got := map[string]bool{}
			for _, v := range set.Performable(ctx, e, "status", inertGuard{}, nil) {
				got[v.To] = v.Allowed
			}
			owned := e.ID == "T-1"
			if want := map[string]bool{"done": owned, "dropped": !owned}; !maps.Equal(got, want) {
				t.Errorf("%s@%s: verdicts %v, want %v", e.ID, e.Face, got, want)
			}
		}
		if b.binds != 1 || !slices.Equal(b.ids, []string{"T-1", "T-2"}) {
			t.Fatalf("binds = %d, ids = %v; want one bind of each id once", b.binds, b.ids)
		}
	})
}

// Performable answers every out-edge with one bind, and agrees with
// enforcement.
func TestPerformable_RelatedBindsOnce(t *testing.T) {
	b := &stubBinder{answer: map[string]bool{"T-1": true}}
	set, err := CompileTransitions(relatedMeta(true), WithTransitionTraversals(b))
	if err != nil {
		t.Fatal(err)
	}
	vs := set.Performable(context.Background(), ent("T-1", "ticket", "open"), "status", inertGuard{}, nil)
	if b.binds != 1 {
		t.Fatalf("binds = %d, want 1", b.binds)
	}
	got := map[string]bool{}
	for _, v := range vs {
		got[v.To] = v.Allowed
	}
	if !got["done"] || got["dropped"] || len(got) != 2 {
		t.Fatalf("verdicts = %v, want done allowed and dropped refused", got)
	}
}

// A machine without related() never binds.
func TestEnforceUpdate_NoRelatedNoBind(t *testing.T) {
	b := &stubBinder{}
	set, err := CompileTransitions(snapshotMeta(), WithTransitionTraversals(b))
	if err != nil {
		t.Fatal(err)
	}
	_ = set.EnforceUpdate(context.Background(), ent("S-1", "snapshot", "in-review"),
		ent("S-1", "snapshot", "approved"), inertGuard{}, nil)
	if b.binds != 0 {
		t.Fatalf("binds = %d, want 0", b.binds)
	}
}

// A primed page binds once; Performable then reads the memo per row, and
// EnforceUpdate ignores it.
func TestPrimeTraversals_OneBindPerPage(t *testing.T) {
	b := &stubBinder{answer: map[string]bool{"T-1": true}}
	set, err := CompileTransitions(relatedMeta(true), WithTransitionTraversals(b))
	if err != nil {
		t.Fatal(err)
	}
	rows := []*entity.Entity{ent("T-1", "ticket", "open"), ent("T-2", "ticket", "open"), ent("T-3", "task", "open")}
	ctx := set.PrimeTraversals(context.Background(), rows, nil)
	if b.binds != 2 {
		t.Fatalf("binds after prime = %d, want one per type", b.binds)
	}
	for _, e := range rows {
		vs := set.Performable(ctx, e, "status", inertGuard{}, nil)
		got := map[string]bool{}
		for _, v := range vs {
			got[v.To] = v.Allowed
		}
		owned := e.ID == "T-1"
		if want := map[string]bool{"done": owned, "dropped": !owned}; !maps.Equal(got, want) {
			t.Errorf("%s: verdicts %v, want %v", e.ID, got, want)
		}
	}
	if b.binds != 2 {
		t.Fatalf("binds after Performable = %d, want no per-row bind", b.binds)
	}
	_ = set.EnforceUpdate(ctx, ent("T-1", "ticket", "open"), ent("T-1", "ticket", "done"), inertGuard{}, nil)
	if b.binds != 3 {
		t.Fatalf("binds after EnforceUpdate = %d, want a live bind", b.binds)
	}
}
