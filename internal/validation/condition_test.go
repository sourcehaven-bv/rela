package validation

import (
	"context"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// condMeta declares a date-bearing type plus a rule slot the tests fill
// in per case.
func condMeta(rules ...metamodel.ValidationRule) *metamodel.Metamodel {
	return &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"taak": {
				Properties: map[string]metamodel.PropertyDef{
					"due":    {Type: metamodel.PropertyTypeDate},
					"status": {Type: metamodel.PropertyTypeString},
					"owner":  {Type: metamodel.PropertyTypeString},
				},
			},
		},
		Validations: rules,
	}
}

func taak(id string, props map[string]any) *entity.Entity {
	return &entity.Entity{ID: id, Type: "taak", Properties: props}
}

// TestThenCondition pins that `then_condition:` asserts an expression
// over the entities a rule selects — the half a filter clause cannot
// express once date arithmetic is involved.
func TestThenCondition(t *testing.T) {
	meta := condMeta(metamodel.ValidationRule{
		Name:        "open-tasks-need-an-owner",
		Description: "an open taak must name an owner",
		EntityType:  "taak",
		When:        []string{"status=open"},
		// Expression rather than `then: ["owner!="]` so the assertion can
		// use composition the filter dialect has no syntax for.
		ThenCondition: "entity.owner ~= nil and entity.owner ~= ''",
		Severity:      "error",
	})
	svc := New(meta, lua.ReadDeps{World: store.TrivialScope()})

	entities := []*entity.Entity{
		taak("T-1", map[string]any{"status": "open", "owner": "alice"}),
		taak("T-2", map[string]any{"status": "open"}), // violates
		taak("T-3", map[string]any{"status": "done"}), // not selected
	}

	violations := svc.Check(context.Background(), entities, nil).Violations
	if len(violations) != 1 {
		t.Fatalf("got %d violations, want 1: %+v", len(violations), violations)
	}
	if violations[0].EntityID != "T-2" {
		t.Errorf("violation on %s, want T-2", violations[0].EntityID)
	}
}

// TestWhenCondition pins that `when_condition:` narrows which entities a
// rule applies to, ANDed with any `when:` clauses.
func TestWhenCondition(t *testing.T) {
	meta := condMeta(metamodel.ValidationRule{
		Name:        "recent-tasks-need-an-owner",
		Description: "a task due within a week must name an owner",
		EntityType:  "taak",
		When:        []string{"status=open"},
		// Only tasks due on or before 2026-08-25 are in scope.
		WhenCondition: "entity.due <= '2026-08-25'",
		Then:          []string{"owner!="},
		Severity:      "error",
	})
	svc := New(meta, lua.ReadDeps{World: store.TrivialScope()})

	entities := []*entity.Entity{
		// selected by both when: and when_condition:, and violates then:
		taak("T-1", map[string]any{"status": "open", "due": "2026-08-20"}),
		// due later — when_condition: excludes it
		taak("T-2", map[string]any{"status": "open", "due": "2026-12-01"}),
		// when: excludes it
		taak("T-3", map[string]any{"status": "done", "due": "2026-08-20"}),
	}

	violations := svc.Check(context.Background(), entities, nil).Violations
	if len(violations) != 1 {
		t.Fatalf("got %d violations, want 1: %+v", len(violations), violations)
	}
	if violations[0].EntityID != "T-1" {
		t.Errorf("violation on %s, want T-1", violations[0].EntityID)
	}
}

// TestConditionAbsent_Unchanged pins that a rule with neither condition
// key behaves exactly as before.
func TestConditionAbsent_Unchanged(t *testing.T) {
	meta := condMeta(metamodel.ValidationRule{
		Name:        "open-tasks-need-an-owner",
		Description: "an open taak must name an owner",
		EntityType:  "taak",
		When:        []string{"status=open"},
		Then:        []string{"owner!="},
		Severity:    "error",
	})
	svc := New(meta, lua.ReadDeps{World: store.TrivialScope()})

	entities := []*entity.Entity{
		taak("T-1", map[string]any{"status": "open", "owner": "alice"}),
		taak("T-2", map[string]any{"status": "open"}),
	}
	violations := svc.Check(context.Background(), entities, nil).Violations
	if len(violations) != 1 || violations[0].EntityID != "T-2" {
		t.Errorf("plain when/then rule changed behavior: %+v", violations)
	}
}

// TestMalformedConditionIsReported pins that a broken condition is
// surfaced as a LoadError rather than silently selecting nothing.
//
// This matters most for when_condition:. Read as "no entity qualified", a
// failure there would make the rule check nothing and report clean.
func TestMalformedConditionIsReported(t *testing.T) {
	tests := []struct {
		name string
		rule metamodel.ValidationRule
	}{
		{"malformed when_condition", metamodel.ValidationRule{
			Name:          "broken-when",
			Description:   "unparseable selector",
			EntityType:    "taak",
			WhenCondition: "days_between(entity.due, today()",
			Then:          []string{"owner!="},
		}},
		{"malformed then_condition", metamodel.ValidationRule{
			Name:          "broken-then",
			Description:   "unparseable assertion",
			EntityType:    "taak",
			When:          []string{"status=open"},
			ThenCondition: "no_such_function(entity.owner)",
		}},
		{"unknown property in condition", metamodel.ValidationRule{
			Name:          "unknown-prop",
			Description:   "references a property that does not exist",
			EntityType:    "taak",
			WhenCondition: "entity.nonexistent == 'x'",
			Then:          []string{"owner!="},
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := New(condMeta(tc.rule), lua.ReadDeps{World: store.TrivialScope()})
			entities := []*entity.Entity{
				taak("T-1", map[string]any{"status": "open"}),
			}
			res := svc.Check(context.Background(), entities, nil)
			if len(res.LoadErrors) == 0 {
				t.Fatal("malformed condition produced no LoadError — it was swallowed")
			}
			if res.LoadErrors[0].RuleName != tc.rule.Name {
				t.Errorf("LoadError names %q, want %q",
					res.LoadErrors[0].RuleName, tc.rule.Name)
			}
		})
	}
}

// TestSelectorEvalErrorIsReported pins that a `when_condition:` failing on one
// entity's values reports the rule as not run on that entity and still judges
// the others (rela#409). An absent value is no failure: the rule does not
// apply.
func TestSelectorEvalErrorIsReported(t *testing.T) {
	svc := New(condMeta(metamodel.ValidationRule{
		Name: "match-needs-due", Description: "a matching taak has a due date", EntityType: "taak",
		WhenCondition: "regex('abc', entity.owner)",
		Then:          []string{"due!="},
	}), lua.ReadDeps{World: store.TrivialScope()})

	res := svc.Check(context.Background(), []*entity.Entity{
		taak("T-1", map[string]any{"owner": "("}),
		taak("T-2", map[string]any{"owner": "a.c"}),
		taak("T-3", map[string]any{"owner": "x"}),
		taak("T-4", map[string]any{}),
	}, nil)

	if len(res.LoadErrors) != 1 || res.LoadErrors[0].RuleName != "match-needs-due" ||
		!strings.Contains(res.LoadErrors[0].Message, `when_condition on "T-1"`) {

		t.Errorf("LoadErrors = %+v, want one naming the rule, the key and T-1", res.LoadErrors)
	}
	if len(res.Violations) != 1 || res.Violations[0].EntityID != "T-2" {
		t.Errorf("Violations = %+v, want only T-2", res.Violations)
	}
}
