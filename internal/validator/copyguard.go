package validator

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/validation"
)

// CopyGuardProblems checks that the declarative part of every rule a
// copy names under `guard.validations` can be evaluated on the face the copy
// reads ([validation.CompilesFor]). Assembly refuses a schema with a problem
// here: such a rule would refuse every copy. A Lua rule's script is not
// checked; one that fails refuses the copy as unchecked and is logged.
func CopyGuardProblems(meta *metamodel.Metamodel) []string {
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(meta.Copies)) {
		def := meta.Copies[name]
		from, err := metamodel.ParseCopyTarget(def.From)
		if err != nil {
			continue
		}
		for _, ruleName := range def.Guard.Validations {
			rule, ok := metamodel.ValidationRuleNamed(meta, ruleName)
			if !ok {
				continue
			}
			if err := validation.CompilesFor(meta, *rule, from.Type, from.Face); err != nil {
				problems = append(problems, fmt.Sprintf("copy %q: guard.validations: %v", name, err))
			}
		}
	}
	return problems
}
