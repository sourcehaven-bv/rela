package validation

import (
	"context"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func ruleCheckMeta(rules ...metamodel.ValidationRule) *metamodel.Metamodel {
	return &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Properties: map[string]metamodel.PropertyDef{
				"title":  {Type: metamodel.PropertyTypeString},
				"status": {Type: metamodel.PropertyTypeString},
				"due":    {Type: metamodel.PropertyTypeDate},
				"count":  {Type: metamodel.PropertyTypeInteger},
				"total":  {Type: metamodel.PropertyTypeInteger, Rollup: &metamodel.RollupDef{}},
			}},
			"note": {Properties: map[string]metamodel.PropertyDef{
				"title": {Type: metamodel.PropertyTypeString},
			}},
		},
		Validations: rules,
	}
}

func TestCheckRules(t *testing.T) {
	tests := []struct {
		name string
		rule metamodel.ValidationRule
		want []string
	}{
		{
			name: "then names an undeclared property",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket",
				Then: []string{"count_relations(entity, 'x')>=1"}},
			want: []string{`validation "r": then: "count_relations(entity, 'x')>=1" on "ticket"`, "unknown property"},
		},
		{
			name: "when names an undeclared property on a typed rule",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket",
				When: []string{"nope=x"}, Then: []string{"title!="}},
			want: []string{`when: "nope=x" on "ticket"`},
		},
		{
			name: "untyped when excludes types without the property",
			rule: metamodel.ValidationRule{Name: "r", When: []string{"status=done"}, Then: []string{"due!="}},
		},
		{
			name: "untyped then is checked on every remaining type",
			rule: metamodel.ValidationRule{Name: "r", Then: []string{"due!="}},
			want: []string{`then: "due!=" on "note"`},
		},
		{
			name: "untyped when that no type declares",
			rule: metamodel.ValidationRule{Name: "r", When: []string{"nope=x"}, Then: []string{"title!="}},
			want: []string{"the rule applies to nothing"},
		},
		{
			name: "fuzzy with wildcard keeps the legacy fallback",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket", Then: []string{"title~urgent*"}},
		},
		{
			name: "empty-value forms on typed properties",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket", Then: []string{"due!=", "count="}},
		},
		{
			name: "roll-up property",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket", Then: []string{"total>1"}},
			want: []string{"roll-up"},
		},
		{
			name: "literal of the wrong type",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket", Then: []string{"count>many"}},
			want: []string{"not an integer"},
		},
		{
			name: "clause that does not parse",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket", Then: []string{"no operator"}},
			want: []string{`validation "r": then:`},
		},
		{
			name: "invalid relations where",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket",
				Relations: map[string]metamodel.RelationConstraint{"x": {Where: []string{"bad"}}}},
			want: []string{`relations "x": invalid where filter`},
		},
		{
			name: "has_relation names its replacement",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket",
				ThenCondition: "has_relation(entity, 'x')"},
			want: []string{"has_relation is not available in validation conditions", "related(entity, '<relation>')"},
		},
		{
			name: "count_relations names its replacement",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket",
				ThenCondition: "count_relations(entity, 'x') >= 2"},
			want: []string{"relations: block"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			problems := CheckRules(ruleCheckMeta(tc.rule))
			got := strings.Join(problems, "\n")
			if len(tc.want) == 0 {
				if len(problems) > 0 {
					t.Fatalf("want no problems, got:\n%s", got)
				}
				return
			}
			if len(problems) != 1 {
				t.Fatalf("want one problem, got %d:\n%s", len(problems), got)
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("problem %q does not contain %q", got, w)
				}
			}
		})
	}
}

func TestCheckRule_UnparseableClauseIsLoadError(t *testing.T) {
	meta := ruleCheckMeta(metamodel.ValidationRule{Name: "r", EntityType: "ticket", Then: []string{"no operator"}})
	es := []*entity.Entity{{ID: "T-1", Type: "ticket", Properties: map[string]any{"title": "a"}}}
	result := New(meta, newMockWorkspace().services(t.TempDir())).Check(context.Background(), es, nil)
	if len(result.LoadErrors) != 1 || result.LoadErrors[0].RuleName != "r" {
		t.Fatalf("want one load error for rule r, got %+v", result.LoadErrors)
	}
}

func TestResultErrors_NameTheRule(t *testing.T) {
	meta := ruleCheckMeta(
		metamodel.ValidationRule{Name: "broken-lua", EntityType: "ticket", Lua: `error("boom")`},
		metamodel.ValidationRule{Name: "broken-clause", EntityType: "ticket", When: []string{"no operator"}},
	)
	es := []*entity.Entity{{ID: "T-1", Type: "ticket", Properties: map[string]any{"title": "a"}}}
	result := New(meta, newMockWorkspace().services(t.TempDir())).Check(context.Background(), es, nil)
	got := result.Errors()
	if len(got) != 2 {
		t.Fatalf("want 2 errors, got %+v", got)
	}
	if got[0].Rule != "broken-clause" || got[0].Kind != ErrorKindLoad {
		t.Errorf("first error = %+v, want a load error of broken-clause", got[0])
	}
	if got[1].Rule != "broken-lua" || got[1].Kind != ErrorKindScript || got[1].EntityID != "T-1" ||
		!strings.Contains(got[1].Message, "boom") || got[1].Script == nil {
		t.Errorf("second error = %+v, want a script error of broken-lua on T-1", got[1])
	}
	if (Result{}).Errors() != nil {
		t.Error("an empty result has no errors")
	}
}
