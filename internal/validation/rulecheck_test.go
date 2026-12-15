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
				"tags":   {Type: metamodel.PropertyTypeString, List: true},
				"days":   {Type: metamodel.PropertyTypeDate, List: true},
				"rws":    {Type: metamodel.PropertyTypeRows},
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
			name: "empty-value forms on lists",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket",
				When: []string{"tags="}, Then: []string{"tags!=", "days!="}},
		},
		{
			name: "fuzzy with wildcard on an integer",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket", Then: []string{"count~fo*"}},
			want: []string{`then: "count~fo*" on "ticket"`, "not supported for integer"},
		},
		{
			name: "rows property",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "ticket", Then: []string{"rws!="}},
			want: []string{"rows properties cannot be filtered"},
		},
		{
			name: "undeclared entity type",
			rule: metamodel.ValidationRule{Name: "r", EntityType: "tikcet", Then: []string{"title!="}},
			want: []string{`entity_type: "tikcet" is not a declared entity type`},
		},
		{
			name: "untyped when also excludes the type from its conditions",
			rule: metamodel.ValidationRule{Name: "r", When: []string{"count>0"}, ThenCondition: "entity.count < 10"},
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

func TestCheckRule_WhenExclusionMatchesLoadCheck(t *testing.T) {
	rule := metamodel.ValidationRule{Name: "r", When: []string{"count>0"}, ThenCondition: "entity.count < 10"}
	meta := ruleCheckMeta(rule)
	if problems := CheckRules(meta); len(problems) > 0 {
		t.Fatalf("load check: %v", problems)
	}
	es := []*entity.Entity{
		{ID: "T-1", Type: "ticket", Properties: map[string]any{"count": 50}},
		{ID: "N-1", Type: "note", Properties: map[string]any{"title": "a"}},
	}
	result := New(meta, newMockWorkspace().services(t.TempDir())).Check(context.Background(), es, nil)
	if result.HasErrors() {
		t.Fatalf("want no rule errors, got %+v", result.Errors())
	}
	if len(result.Violations) != 1 || result.Violations[0].EntityID != "T-1" {
		t.Fatalf("want one violation on T-1, got %+v", result.Violations)
	}
}

func TestResultErrors_ScriptErrorsOfTwoRules(t *testing.T) {
	meta := ruleCheckMeta(
		metamodel.ValidationRule{Name: "a", EntityType: "ticket", Lua: `error("one")`},
		metamodel.ValidationRule{Name: "b", EntityType: "ticket", Lua: `error("two")`},
	)
	es := []*entity.Entity{{ID: "T-1", Type: "ticket", Properties: map[string]any{"title": "a"}}}
	got := New(meta, newMockWorkspace().services(t.TempDir())).Check(context.Background(), es, nil).Errors()
	rules := map[string]string{}
	for _, e := range got {
		rules[e.Rule] = e.Message
	}
	if len(got) != 2 || !strings.Contains(rules["a"], "one") || !strings.Contains(rules["b"], "two") {
		t.Fatalf("want each script error under its own rule, got %+v", got)
	}
}

// TestCheckRules_RelationWhere pins that a `where:` clause that can never be
// judged is refused when the schema loads.
func TestCheckRules_RelationWhere(t *testing.T) {
	for where, want := range map[string]string{
		"status=done":   "",
		"count>5":       "",
		"count>":        "invalid integer",
		"count=abc":     "invalid integer",
		"total>5":       "roll-up",
		"due<$today":    "",
		"due<soon":      "invalid date",
		"undeclared=1":  "",
		"status=~^done": "",
	} {
		t.Run(where, func(t *testing.T) {
			meta := ruleCheckMeta(metamodel.ValidationRule{Name: "r", EntityType: "note",
				Relations: map[string]metamodel.RelationConstraint{"about": {Where: []string{where}, Max: new(0)}}})
			meta.Relations = map[string]metamodel.RelationDef{"about": {From: []string{"note"}, To: []string{"ticket"}}}
			meta.Entities["ticket"].Properties["total"] = metamodel.PropertyDef{
				Type: metamodel.PropertyTypeInteger, Rollup: &metamodel.RollupDef{}}
			got := strings.Join(CheckRules(meta), "\n")
			if (got == "") != (want == "") || !strings.Contains(got, want) {
				t.Fatalf("problems = %q, want %q", got, want)
			}
		})
	}
}
