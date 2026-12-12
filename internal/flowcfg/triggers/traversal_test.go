package triggers

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/testutil"
)

func traversalMeta() *metamodel.Metamodel {
	m := datePropMeta()
	m.Entities["person"] = metamodel.EntityDef{Properties: map[string]metamodel.PropertyDef{
		"name": {Type: metamodel.PropertyTypeString},
	}}
	m.Relations = map[string]metamodel.RelationDef{"owned-by": {From: []string{"taak"}, To: []string{"person"}}}
	return m
}

// stubBinder answers every traversal with answer, or fails with err.
type stubBinder struct {
	answer bool
	err    error
	calls  int
	ids    []string
}

func (s *stubBinder) Bind(
	_ context.Context, _ string, ids []string, _ ...*predicate.Program,
) (func(string) predicate.TraversalFunc, error) {
	s.calls++
	s.ids = ids
	if s.err != nil {
		return nil, s.err
	}
	return func(string) predicate.TraversalFunc {
		return func(predicate.Value, predicate.TraversalSpec) (bool, error) { return s.answer, nil }
	}, nil
}

// updAutomation is condAutomation on a property change: a `created` trigger
// refuses related(), since the entity's relations do not exist yet.
func updAutomation(cond string) Rule {
	def := condAutomation(cond)
	def.On.Created = false
	def.On.Property = "due"
	return def
}

// delAutomation is condAutomation on a delete.
func delAutomation(cond string) Rule {
	def := condAutomation(cond)
	def.On.Created = false
	def.On.Deleted = true
	return def
}

// updated fires updAutomation: due changes on id.
func updated(id string) Event {
	old := buildEntity(testutil.Entity("taak").ID(id).With("due", "2026-01-01"))
	cur := buildEntity(testutil.Entity("taak").ID(id).With("due", "2026-02-01"))
	return Event{Type: EventEntityUpdated, Entity: cur, OldEntity: old}
}

func TestProcess_Traversal(t *testing.T) {
	for _, tc := range []struct {
		name     string
		cond     string
		binder   *stubBinder
		wantFire bool
		wantWarn bool
	}{
		{"related holds", "related(entity, 'owned-by')", &stubBinder{answer: true}, true, false},
		{"related fails", "related(entity, 'owned-by')", &stubBinder{answer: false}, false, false},
		{"error does not fire, even negated", "not related(entity, 'owned-by')",
			&stubBinder{err: errors.New("boom")}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine, err := New(traversalMeta(),
				[]Rule{updAutomation(tc.cond)}, WithTraversals(tc.binder))
			if err != nil {
				t.Fatal(err)
			}
			res := engine.Process(context.Background(), updated("taak-1"))
			if fired := res.PropertiesSet["status"] == "due-soon"; fired != tc.wantFire {
				t.Fatalf("fired = %v, want %v", fired, tc.wantFire)
			}
			if warned := len(res.Warnings) > 0; warned != tc.wantWarn {
				t.Fatalf("warnings = %v, want some: %v", res.Warnings, tc.wantWarn)
			}
			if tc.binder.calls != 1 || len(tc.binder.ids) != 1 || tc.binder.ids[0] != "taak-1" {
				t.Fatalf("Bind calls/ids = %d/%v, want one call for the triggering entity", tc.binder.calls, tc.binder.ids)
			}
		})
	}
}

func TestProcess_NoTraversalNoBind(t *testing.T) {
	b := &stubBinder{}
	engine, err := New(traversalMeta(),
		[]Rule{updAutomation("entity.status == nil")}, WithTraversals(b))
	if err != nil {
		t.Fatal(err)
	}
	engine.Process(context.Background(), updated("taak-1"))
	if b.calls != 0 {
		t.Fatalf("Bind calls = %d, want 0 for a condition without related()", b.calls)
	}
}

// copyAutomation is condAutomation fired only by copy.
func copyAutomation(cond, copyName string) Rule {
	def := condAutomation(cond)
	def.On.Created = false
	def.On.Copy = []string{copyName}
	return def
}

// related() still loads on a copy into an existing entity, and on a copy into
// a new one when another event key selects the trigger.
func TestNewEngine_RelatedOnCopyLoads(t *testing.T) {
	both := copyAutomation("related(entity, 'owned-by')", "spawn")
	both.On.Property = "due"
	for name, def := range map[string]Rule{
		"copy into a face": copyAutomation("related(entity, 'owned-by')", "revise"),
		"copy with update": both,
	} {
		t.Run(name, func(t *testing.T) {
			meta := traversalMeta()
			meta.Copies = map[string]metamodel.CopyDef{
				"spawn": {From: "taak", To: "new taak"}, "revise": {From: "taak", To: "taak"},
			}
			if _, err := New(meta, []Rule{def}, WithTraversals(&stubBinder{})); err != nil {
				t.Fatalf("New: %v", err)
			}
		})
	}
}

func TestNewEngine_RelatedRefusedAtLoad(t *testing.T) {
	for _, tc := range []struct {
		name string
		def  Rule
		opts []Option
		want string
	}{
		{"no binder", updAutomation("related(entity, 'owned-by')"), nil, "no store"},
		{"unknown relation", updAutomation("related(entity, 'nope')"), []Option{WithTraversals(&stubBinder{})}, "nope"},
		{"created trigger", condAutomation("related(entity, 'owned-by')"), []Option{WithTraversals(&stubBinder{})},
			"created"},
		{"deleted trigger", delAutomation("related(entity, 'owned-by')"), []Option{WithTraversals(&stubBinder{})},
			"with `on.deleted`"},
		{"copy into a new entity", copyAutomation("related(entity, 'owned-by')", "spawn"),
			[]Option{WithTraversals(&stubBinder{})}, `copy "spawn" creates a new entity`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			meta := traversalMeta()
			meta.Copies = map[string]metamodel.CopyDef{"spawn": {From: "taak", To: "new taak"}}
			_, err := New(meta, []Rule{tc.def}, tc.opts...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one mentioning %q", err, tc.want)
			}
		})
	}
}

// A row on a named face gets its id's answer (TKT-1TVR82B): the trigger fires
// exactly when it would on the id.
func TestProcess_TraversalOnNamedFace(t *testing.T) {
	for name, related := range map[string]bool{"unrelated fires": false, "related does not fire": true} {
		t.Run(name, func(t *testing.T) {
			b := &stubBinder{answer: related}
			engine, err := New(traversalMeta(),
				[]Rule{updAutomation("not related(entity, 'owned-by')")}, WithTraversals(b))
			if err != nil {
				t.Fatal(err)
			}
			ev := updated("taak-1")
			ev.Entity.Face, ev.OldEntity.Face = "draft", "draft"
			res := engine.Process(context.Background(), ev)
			if fired := res.PropertiesSet["status"] == "due-soon"; fired == related || len(res.Warnings) != 0 {
				t.Fatalf("fired=%v warnings=%v, want it to fire only when unrelated", fired, res.Warnings)
			}
		})
	}
}

// TestProcess_GuardRunsOnlyWhenSelected pins the order of TKT-GS7THPA: an
// event selects its triggers before any guard runs. An update that does not
// change the trigger's property binds no traversal and reports no warning
// for a condition that could not be evaluated; before, it did both.
func TestProcess_GuardRunsOnlyWhenSelected(t *testing.T) {
	b := &stubBinder{err: errors.New("boom")}
	engine, err := New(traversalMeta(),
		[]Rule{updAutomation("related(entity, 'owned-by')")}, WithTraversals(b))
	if err != nil {
		t.Fatal(err)
	}
	same := buildEntity(testutil.Entity("taak").ID("taak-1").With("due", "2026-01-01"))
	res := engine.Process(context.Background(), Event{Type: EventEntityUpdated, Entity: same, OldEntity: same})
	if len(res.Warnings) != 0 || b.calls != 0 {
		t.Fatalf("unselected trigger: warnings %v, Bind calls %d; want none", res.Warnings, b.calls)
	}
	res = engine.Process(context.Background(), updated("taak-2"))
	if len(res.Warnings) != 1 || b.calls != 1 {
		t.Fatalf("selected trigger: warnings %v, Bind calls %d; want one of each", res.Warnings, b.calls)
	}
}
