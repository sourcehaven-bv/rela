package triggers

import (
	"context"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/testutil"
)

// intPropMeta is a metamodel with one entity type ("bug") carrying an
// integer property ("count"), used to exercise type-aware comparison.
func intPropMeta() *metamodel.Metamodel {
	return &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"bug": {
				Properties: map[string]metamodel.PropertyDef{
					"count":  {Type: metamodel.PropertyTypeInteger},
					"status": {Type: metamodel.PropertyTypeString},
				},
			},
		},
	}
}

// TestEngine_WhenCondition_IntegerComparisonIsNumeric pins the C2 fix:
// a `when: count>9` condition on an integer property must compare
// numerically (10 > 9 → true), not lexicographically ("10" < "9" →
// false). With the metamodel wired, the automation fires; the old
// string-only path would have skipped it.
func TestEngine_WhenCondition_IntegerComparisonIsNumeric(t *testing.T) {
	auto := newAutomation().
		OnCreate("bug").
		When("count>9").
		Set("status", "escalated").
		Build()

	ent := buildEntity(testutil.Entity("bug").With("count", 10))

	t.Run("with metamodel: numeric comparison fires", func(t *testing.T) {
		engine := mustEngine(t, intPropMeta())
		useAutomations(engine, []Rule{auto})

		result := engine.Process(context.Background(), Event{Type: EventEntityCreated, Entity: ent})
		if result.PropertiesSet["status"] != "escalated" {
			t.Errorf("expected count>9 to match numerically for count=10; PropertiesSet=%v", result.PropertiesSet)
		}
	})

	t.Run("without metamodel: string comparison (legacy) does not fire", func(t *testing.T) {
		// Documents the pre-fix behavior: "10" > "9" is false
		// lexicographically, so the condition wrongly fails. Engines
		// built without a metamodel keep this string-only behavior.
		engine := NewEngine([]Rule{auto})

		result := engine.Process(context.Background(), Event{Type: EventEntityCreated, Entity: ent})
		if result.PropertiesSet["status"] == "escalated" {
			t.Error("string-only engine unexpectedly compared numerically")
		}
	})
}

// TestEngine_Validation_IntegerComparisonIsNumeric pins the same fix on
// the validate: path. `validate: count<100` must pass numerically for
// count=10 (10 < 100), where lexicographically "10" < "100" also holds —
// so use a case where the two disagree: count=10 vs threshold 9.
func TestEngine_Validation_IntegerComparisonIsNumeric(t *testing.T) {
	// validate check "count<9" should FAIL for count=10 (10 is not < 9).
	// Lexicographically "10" < "9" is TRUE, so the buggy path would
	// consider the entity valid and emit no warning.
	auto := newAutomation().
		OnCreate("bug").
		ValidateWarning("count<9", "count must be under 9").
		Build()

	ent := buildEntity(testutil.Entity("bug").With("count", 10))

	engine := mustEngine(t, intPropMeta())
	useAutomations(engine, []Rule{auto})

	result := engine.Process(context.Background(), Event{Type: EventEntityCreated, Entity: ent})
	if !result.HasWarnings() {
		t.Error("expected a warning: count=10 is not < 9 numerically")
	}
}

// TestEngine_WhenCondition_UnknownPropertyFallsBackToString pins that a
// `when:` on a property the metamodel doesn't declare still evaluates
// (via string matching) rather than being silently dropped.
func TestEngine_WhenCondition_UnknownPropertyFallsBackToString(t *testing.T) {
	auto := newAutomation().
		OnCreate("bug").
		When("adhoc=yes").
		Set("status", "tagged").
		Build()

	ent := buildEntity(testutil.Entity("bug").With("adhoc", "yes"))

	engine := mustEngine(t, intPropMeta())
	useAutomations(engine, []Rule{auto})

	result := engine.Process(context.Background(), Event{Type: EventEntityCreated, Entity: ent})
	if result.PropertiesSet["status"] != "tagged" {
		t.Errorf("undeclared property should still match via string fallback; PropertiesSet=%v", result.PropertiesSet)
	}
}

// TestEngine_WhenCondition_UntranspilableClauseKeepsLegacyVerdict pins
// RR-G9KT8H: a regex operator on an INTEGER property is something
// filter.Match rejects (regex is string-only), so the automation must
// NOT fire. The predicate transpiler can't express regex-on-int either,
// so matchTyped falls back to filter.Match — it must reproduce that
// reject, NOT drop to the string matcher (which would happily regex the
// stringified "5" and wrongly fire).
func TestEngine_WhenCondition_UntranspilableClauseKeepsLegacyVerdict(t *testing.T) {
	auto := newAutomation().
		OnCreate("bug").
		When("count=~[0-9]"). // regex on an integer property
		Set("status", "escalated").
		Build()

	ent := buildEntity(testutil.Entity("bug").With("count", 5))

	engine := mustEngine(t, intPropMeta())
	useAutomations(engine, []Rule{auto})

	result := engine.Process(context.Background(), Event{Type: EventEntityCreated, Entity: ent})
	if result.PropertiesSet["status"] == "escalated" {
		t.Error("regex on an integer property must NOT fire (filter.Match rejects it); " +
			"the string-fallback verdict flip is not fixed")
	}
}

// TestEngine_WhenCondition_DateListVariable pins that a date variable in a
// clause on a list of dates is bound to the engine's clock.
func TestEngine_WhenCondition_DateListVariable(t *testing.T) {
	meta := intPropMeta()
	meta.Entities["bug"].Properties["days"] = metamodel.PropertyDef{Type: metamodel.PropertyTypeDate, List: true}
	today := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	for clause, want := range map[string]bool{
		"days=$today": true, "days!=$today": false, "days=$tomorrow": false, "days!=$tomorrow": true,
	} {
		t.Run(clause, func(t *testing.T) {
			rule := newAutomation().OnCreate("bug").When(clause).Set("status", "escalated").Build()
			engine, err := New(meta, []Rule{rule}, WithClock(func() time.Time { return today.Add(9 * time.Hour) }))
			if err != nil {
				t.Fatal(err)
			}
			ent := buildEntity(testutil.Entity("bug").With("days", []any{today}))
			result := engine.Process(context.Background(), Event{Type: EventEntityCreated, Entity: ent})
			if fired := result.PropertiesSet["status"] == "escalated"; fired != want {
				t.Errorf("fired = %v, want %v", fired, want)
			}
		})
	}
}

// mustEngine builds an engine from a metamodel, failing the test if a
// definition cannot be honored as written.
func mustEngine(t *testing.T, meta *metamodel.Metamodel) *Engine {
	t.Helper()
	e, err := New(meta, nil)
	if err != nil {
		t.Fatalf("NewEngineFromMetamodel: %v", err)
	}
	return e
}
