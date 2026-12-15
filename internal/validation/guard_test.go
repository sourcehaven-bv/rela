package validation

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// TestCheckGuard_RuleNotDecided pins that a guard rule that did not really judge
// the entity is reported as not run, while a rule about an empty value simply
// does not apply.
func TestCheckGuard_RuleNotDecided(t *testing.T) {
	when := metamodel.ValidationRule{Name: "r", EntityType: "ticket",
		When: []string{"count>1000"}, Then: []string{"title=approved"}}
	cond := metamodel.ValidationRule{Name: "r", EntityType: "ticket",
		WhenCondition: "entity.count > 1000", Then: []string{"title=approved"}}
	equal := metamodel.ValidationRule{Name: "r", EntityType: "ticket",
		WhenCondition: "entity.count == 5000", Then: []string{"title=approved"}}
	then := metamodel.ValidationRule{Name: "r", EntityType: "ticket", ThenCondition: "entity.count ~= 5000"}
	either := metamodel.ValidationRule{Name: "r", EntityType: "ticket",
		WhenCondition: "entity.count > 5 or entity.status == 'done'", Then: []string{"title=approved"}}
	otherType := metamodel.ValidationRule{Name: "r", EntityType: "note", Then: []string{"title=approved"}}
	for _, tc := range []struct {
		name           string
		rule           metamodel.ValidationRule
		props          map[string]any
		wantUnchecked  bool
		wantViolations int
	}{
		{"when applies", when, map[string]any{"count": 5000}, false, 1},
		{"when off-type", when, map[string]any{"count": "5.000"}, true, 0},
		{"when empty", when, map[string]any{"count": ""}, false, 0},
		{"when absent", when, nil, false, 0},
		{"condition off-type", cond, map[string]any{"count": "5.000"}, true, 0},
		{"condition absent", cond, nil, false, 0},
		{"equality off-type", equal, map[string]any{"count": "5.000"}, true, 0},
		{"then off-type", then, map[string]any{"count": "5.000"}, true, 0},
		{"or with an empty side", either, map[string]any{"status": "done"}, true, 0},
		{"or with both sides", either, map[string]any{"status": "done", "count": 1}, false, 1},
		{"or with nothing set", either, nil, false, 0},
		{"rule about another type", otherType, nil, true, 0},
		{"off-type value the rule does not read", when, map[string]any{"count": 1, "due": "soon"}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := New(ruleCheckMeta(tc.rule), lua.ReadDeps{World: store.TrivialScope()})
			res := svc.CheckGuard(t.Context(), tc.rule, &entity.Entity{ID: "T-1", Type: "ticket", Properties: tc.props})
			if res.HasErrors() != tc.wantUnchecked || len(res.Violations) != tc.wantViolations {
				t.Fatalf("errors %+v, violations %+v; want unchecked %v, %d violations",
					res.LoadErrors, res.Violations, tc.wantUnchecked, tc.wantViolations)
			}
			if tc.wantUnchecked && strings.Contains(res.LoadErrors[0].Message, "5.000") {
				t.Errorf("the message quotes the value: %q", res.LoadErrors[0].Message)
			}
		})
	}
}

// TestCheckRules_GuardRuleThatNeverRuns pins that a copy guard cannot name a
// rule whose `when:` leaves out the type the copy reads.
func TestCheckRules_GuardRuleThatNeverRuns(t *testing.T) {
	meta := ruleCheckMeta(metamodel.ValidationRule{Name: "r", When: []string{"status=done"}, Then: []string{"title!="}})
	copies := func(from string) map[string]metamodel.CopyDef {
		return map[string]metamodel.CopyDef{"publish": {From: from, Guard: metamodel.CopyGuard{Validations: []string{"r"}}}}
	}
	meta.Copies = copies("ticket@draft")
	if problems := CheckRules(meta); len(problems) != 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
	meta.Copies = copies("note@draft")
	problems := CheckRules(meta)
	if len(problems) != 1 || !strings.Contains(problems[0], `copy "publish"`) || !strings.Contains(problems[0], `"note"`) {
		t.Fatalf("problems = %v, want one naming the copy and the type", problems)
	}
}

// TestCheckGuard_TypedList pins that a guard may use a filter on a list of
// numbers: the schema loads, and a malformed list refuses the copy.
func TestCheckGuard_TypedList(t *testing.T) {
	rule := metamodel.ValidationRule{Name: "r", EntityType: "ticket",
		When: []string{"counts=5"}, Then: []string{"title=approved"}}
	meta := ruleCheckMeta(rule)
	meta.Entities["ticket"].Properties["counts"] = metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger, List: true}
	meta.Copies = map[string]metamodel.CopyDef{"publish": {From: "ticket@draft",
		Guard: metamodel.CopyGuard{Validations: []string{"r"}}}}
	if problems := CheckRules(meta); len(problems) != 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
	svc := New(meta, lua.ReadDeps{World: store.TrivialScope()})
	for _, tc := range []struct {
		name           string
		counts         []any
		wantUnchecked  bool
		wantViolations int
	}{
		{"rule applies", []any{5}, false, 1},
		{"rule does not apply", []any{6}, false, 0},
		{"malformed element", []any{"x"}, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := svc.CheckGuard(t.Context(), rule, &entity.Entity{ID: "T-1", Type: "ticket",
				Properties: map[string]any{"counts": tc.counts}})
			if res.HasErrors() != tc.wantUnchecked || len(res.Violations) != tc.wantViolations {
				t.Fatalf("errors %+v, violations %+v; want unchecked %v, %d violations",
					res.LoadErrors, res.Violations, tc.wantUnchecked, tc.wantViolations)
			}
		})
	}
}
