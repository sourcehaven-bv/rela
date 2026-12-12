package queryplan_test

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
	"github.com/Sourcehaven-BV/rela/internal/queryplan"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

func unionMeta() *metamodel.Metamodel {
	meta := conditionMeta()
	meta.Relations = map[string]metamodel.RelationDef{
		"about": {From: []string{"task"}, To: []string{"task", "bug"}},
	}
	return meta
}

func renderTyped(c queryplan.LoweredCond) string {
	var args []string
	for _, a := range c.Args {
		args = append(args, renderTyped(a))
	}
	switch c.Op {
	case store.CondRelated:
		return "rel(" + strings.Join(c.Traversal.Path, ".") + ":" + c.Traversal.EntityType + ")"
	case store.CondOr:
		return "or(" + strings.Join(args, ", ") + ")"
	case store.CondNot:
		return "not(" + strings.Join(args, ", ") + ")"
	default:
		return renderLowered(c)
	}
}

func TestLowerCondition_UntypedUnionIsAnOrPerType(t *testing.T) {
	meta := unionMeta()
	for _, tc := range []struct {
		src, where, trav string
	}{
		{src: "related(entity, 'about')", where: "or(rel(about:task), rel(about:bug))"},
		{src: "not related(entity, 'about')", where: "not(or(rel(about:task), rel(about:bug)))"},
		{src: "related(entity, 'about', { id = 'BUG-1' })", where: "or(rel(about:task), rel(about:bug))"},
		{src: "related(entity, 'about', { type = 'bug' })", trav: "about:bug"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			prog, err := predicatefns.NewEvaluator(meta).CompileWithCurrentUser("task", tc.src)
			if err != nil {
				t.Fatal(err)
			}
			if err := predicatefns.ValidateTraversals(meta, "task", prog); err != nil {
				t.Fatalf("validation refused it: %v", err)
			}
			got, ok := queryplan.LowerCondition(prog, meta, "task", queryplan.Request{})
			if !ok {
				t.Fatal("did not lower")
			}
			where := ""
			if got.Where != nil {
				where = renderTyped(*got.Where)
			}
			if where != tc.where {
				t.Errorf("where = %q, want %q", where, tc.where)
			}
			var trav []string
			for _, term := range got.Traversals {
				trav = append(trav, strings.Join(term.Spec.Path, ".")+":"+term.Spec.EntityType)
			}
			if g := strings.Join(trav, " "); g != tc.trav {
				t.Errorf("traversals = %q, want %q", g, tc.trav)
			}
		})
	}
}

func TestLowerScope_RefusesUntypedUnion(t *testing.T) {
	meta := unionMeta()
	ev := predicatefns.NewEvaluator(meta)
	untyped, err := ev.CompileWithCurrentUser("task", "related(entity, 'about')")
	if err != nil {
		t.Fatal(err)
	}
	if rel := queryplan.ScopeUnionTraversal(untyped, meta, "task"); rel != "about" {
		t.Errorf("ScopeUnionTraversal = %q, want about", rel)
	}
	if _, ok := queryplan.LowerScope(untyped, meta, "task", "PERS-1"); ok {
		t.Error("LowerScope lowered an untyped union, which needs an or")
	}
	typed, err := ev.CompileWithCurrentUser("task", "related(entity, 'about', { type = 'bug' })")
	if err != nil {
		t.Fatal(err)
	}
	if rel := queryplan.ScopeUnionTraversal(typed, meta, "task"); rel != "" {
		t.Errorf("ScopeUnionTraversal(typed) = %q, want none", rel)
	}
	if _, ok := queryplan.LowerScope(typed, meta, "task", "PERS-1"); !ok {
		t.Error("LowerScope declined a typed traversal")
	}
}

func TestTraversalIndexSpecs_UntypedUnionDerivesNone(t *testing.T) {
	meta := unionMeta()
	prog, err := predicatefns.NewEvaluator(meta).CompileWithCurrentUser("task", "related(entity, 'about')")
	if err != nil {
		t.Fatal(err)
	}
	if got := queryplan.TraversalIndexSpecs(prog, meta, "task"); len(got) != 0 {
		t.Fatalf("specs = %v, want none", got)
	}
}

func TestLowerCondition_UntypedUnionBindsCurrentUserIDPerType(t *testing.T) {
	meta := unionMeta()
	prog, err := predicatefns.NewEvaluator(meta).CompileWithCurrentUser("task",
		"related(entity, 'about', { id = current_user.id })")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := queryplan.LowerCondition(prog, meta, "task", queryplan.Request{}); ok {
		t.Fatal("lowered without an identity")
	}
	got, ok := queryplan.LowerCondition(prog, meta, "task", queryplan.Request{Identity: "BUG-1"})
	if !ok || got.Where == nil || len(got.Where.Args) != 2 {
		t.Fatalf("lowering = %+v, %v; want an or of two leaves", got, ok)
	}
	for _, leaf := range got.Where.Args {
		if leaf.Traversal.ID != predicate.NewString("BUG-1") || len(leaf.Traversal.Refs) != 0 {
			t.Errorf("%s leaf not bound: %+v", leaf.Traversal.EntityType, leaf.Traversal)
		}
	}
}
