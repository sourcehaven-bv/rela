package validation

import (
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
)

// CompilesFor reports why rule cannot be evaluated on a row of entityType at
// face, or nil when it can. It parses the rule's filters and compiles its
// conditions, which otherwise fail only when the rule runs, and refuses a
// related(...) condition or a relations: constraint on a named face, which
// [Service.CheckRule] cannot answer there: it counts the edges of every face.
// A copy guard calls it at startup, so a rule it names cannot silently stop
// checking.
func CompilesFor(meta *metamodel.Metamodel, rule metamodel.ValidationRule, entityType, face string) error {
	for _, f := range [][]string{rule.When, rule.Then} {
		if _, err := filter.ParseAll(f); err != nil {
			return fmt.Errorf("validation %q: %w", rule.Name, err)
		}
	}
	for rel, c := range rule.Relations {
		if _, err := filter.ParseAll(c.Where); err != nil {
			return fmt.Errorf("validation %q: relations %q: %w", rule.Name, rel, err)
		}
		if face != "" {
			return fmt.Errorf("validation %q: relations %q cannot be counted on the named face %q",
				rule.Name, rel, face)
		}
	}
	ev := predicatefns.NewEvaluator(meta)
	for _, src := range []string{rule.WhenCondition, rule.ThenCondition} {
		if src == "" {
			continue
		}
		prog, err := ev.Compile(entityType, src)
		if err == nil {
			err = predicatefns.ValidateTraversals(meta, entityType, prog)
		}
		if err != nil {
			return fmt.Errorf("validation %q: condition %q on %q: %w", rule.Name, src, entityType, err)
		}
		if face != "" && len(prog.Traversals()) > 0 {
			return fmt.Errorf("validation %q: %s(...) cannot be answered on the named face %q",
				rule.Name, predicate.FuncRelated, face)
		}
	}
	return nil
}
