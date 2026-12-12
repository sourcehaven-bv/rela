package predicatefns_test

import (
	"context"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
)

// TestTypedEmptyValueFormsMatchFilter pins prop= and prop!= on typed and
// list properties to filter.MatchAll's verdicts. They used to compare the
// field with an empty string and did not compile.
//
// A stored value of the wrong type is the one deliberate difference: the
// predicate engine reads it as nil, as in every other condition, so it
// counts as empty here while filter counted it as present
// (TestTypedEmptyValueForms_MalformedValueIsEmpty).
func TestTypedEmptyValueFormsMatchFilter(t *testing.T) {
	def := metamodel.EntityDef{Properties: map[string]metamodel.PropertyDef{
		"due":   {Type: metamodel.PropertyTypeDate},
		"at":    {Type: metamodel.PropertyTypeDatetime},
		"count": {Type: metamodel.PropertyTypeInteger},
		"cost":  {Type: metamodel.PropertyTypeDecimal},
		"done":  {Type: metamodel.PropertyTypeBoolean},
		"tags":  {Type: metamodel.PropertyTypeString, List: true},
	}}
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{"task": def}}
	ev := predicatefns.NewEvaluator(meta)
	set := map[string]any{
		"due": "2026-01-02", "at": "2026-01-02T03:04:05Z", "count": 3, "cost": "1.50", "done": true,
		"tags": []any{"a"},
	}
	for prop, value := range set {
		for _, op := range []string{"=", "!="} {
			clause := prop + op
			t.Run(clause, func(t *testing.T) {
				f, err := filter.Parse(clause)
				if err != nil {
					t.Fatal(err)
				}
				prog, err := ev.CompileFilter("task", []*filter.Filter{f})
				if err != nil {
					t.Fatalf("compile %s: %v", clause, err)
				}
				for name, props := range map[string]map[string]any{
					"set": {prop: value}, "empty": {prop: ""}, "empty list": {prop: []any{}}, "missing": {},
				} {
					want, err := filter.MatchAll(
						filter.Record{ID: "T-1", Type: "task", Properties: props}, []*filter.Filter{f}, &def, meta)
					if err != nil {
						t.Fatalf("%s: filter: %v", name, err)
					}
					got, err := ev.Matches(context.Background(), prog, "task", "T-1", props)
					if err != nil {
						t.Fatalf("%s: predicate: %v", name, err)
					}
					if got != want {
						t.Errorf("%s: predicate %v, filter %v", name, got, want)
					}
				}
			})
		}
	}
}

func TestTypedEmptyValueForms_MalformedValueIsEmpty(t *testing.T) {
	def := metamodel.EntityDef{Properties: map[string]metamodel.PropertyDef{
		"due":   {Type: metamodel.PropertyTypeDate},
		"count": {Type: metamodel.PropertyTypeInteger},
	}}
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{"task": def}}
	ev := predicatefns.NewEvaluator(meta)
	for prop, garbage := range map[string]any{"due": "soon", "count": "abc"} {
		for op, want := range map[string]bool{"=": true, "!=": false} {
			clause := prop + op
			f, err := filter.Parse(clause)
			if err != nil {
				t.Fatal(err)
			}
			prog, err := ev.CompileFilter("task", []*filter.Filter{f})
			if err != nil {
				t.Fatalf("compile %s: %v", clause, err)
			}
			got, err := ev.Matches(context.Background(), prog, "task", "T-1", map[string]any{prop: garbage})
			if err != nil {
				t.Fatalf("%s: %v", clause, err)
			}
			if got != want {
				t.Errorf("%s on %q = %v, want %v", clause, garbage, got, want)
			}
		}
	}
}
