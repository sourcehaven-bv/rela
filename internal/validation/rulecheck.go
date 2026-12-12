package validation

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
)

// CheckRules checks every validation rule against the entity types it
// applies to and returns one message per problem. A schema with problems
// must not load: a broken rule either reports every entity or never runs,
// and neither is visible as an error once the rule is running.
//
// A `when:` clause naming a property a type lacks excludes that type from
// a rule without `entity_type:`; on a typed rule it is a problem. Every
// other clause and condition must compile on each remaining type. Only a
// clause the legacy matcher accepts and predicate cannot express
// ([predicatefns.ErrNotTranspilable]) passes without compiling.
func CheckRules(meta *metamodel.Metamodel) []string {
	ev := predicatefns.NewEvaluator(meta)
	var problems []string
	for i := range meta.Validations {
		problems = append(problems, checkRule(meta, ev, &meta.Validations[i])...)
	}
	return problems
}

func checkRule(meta *metamodel.Metamodel, ev *predicatefns.Evaluator, rule *metamodel.ValidationRule) []string {
	label := fmt.Sprintf("validation %q", rule.Name)
	var problems []string
	add := func(format string, args ...any) {
		problems = append(problems, label+": "+fmt.Sprintf(format, args...))
	}
	when, whenErr := filter.ParseAll(rule.When)
	if whenErr != nil {
		add("when: %v", whenErr)
	}
	then, thenErr := filter.ParseAll(rule.Then)
	if thenErr != nil {
		add("then: %v", thenErr)
	}
	for rel, c := range rule.Relations {
		if _, err := filter.ParseAll(c.Where); err != nil {
			add("relations %q: invalid where filter: %v", rel, err)
		}
	}
	if whenErr != nil || thenErr != nil {
		return problems
	}
	typed := rule.TargetTypes() != nil
	applies := 0
	for _, typ := range ruleTypes(meta, rule) {
		if _, ok := meta.GetEntityDef(typ); !ok {
			continue
		}
		excluded, whenProblems := checkClauses(ev, typ, rule.When, when, !typed)
		for _, p := range whenProblems {
			add("when: %s on %q: %s", p.clause, typ, p.reason)
		}
		if excluded {
			continue
		}
		applies++
		_, thenProblems := checkClauses(ev, typ, rule.Then, then, false)
		for _, p := range thenProblems {
			add("then: %s on %q: %s", p.clause, typ, p.reason)
		}
		for _, src := range []string{rule.WhenCondition, rule.ThenCondition} {
			if src == "" {
				continue
			}
			if err := compileCondition(meta, ev, typ, src); err != nil {
				add("condition %q on %q: %v", src, typ, err)
			}
		}
	}
	if !typed && len(when) > 0 && applies == 0 {
		add("when: names a property no entity type declares, so the rule applies to nothing")
	}
	return problems
}

type clauseProblem struct {
	clause string
	reason string
}

// checkClauses compiles each parsed clause for typ; raw holds the clauses
// as written, in the same order. With exclude set, an unknown property
// excludes the type instead of being a problem.
func checkClauses(
	ev *predicatefns.Evaluator, typ string, raw []string, filters []*filter.Filter, exclude bool,
) (bool, []clauseProblem) {
	var problems []clauseProblem
	for i, f := range filters {
		_, err := ev.CompileFilter(typ, []*filter.Filter{f})
		switch {
		case err == nil, errors.Is(err, predicatefns.ErrNotTranspilable):
		case exclude && errors.Is(err, predicatefns.ErrUnknownProperty):
			return true, nil
		default:
			problems = append(problems, clauseProblem{clause: fmt.Sprintf("%q", raw[i]), reason: err.Error()})
		}
	}
	return false, problems
}

func compileCondition(meta *metamodel.Metamodel, ev *predicatefns.Evaluator, typ, src string) error {
	prog, err := ev.Compile(typ, src)
	if err == nil {
		err = predicatefns.ValidateTraversals(meta, typ, prog)
	}
	return withConditionHint(err)
}

// relationFuncHints names the validation replacement for the graph
// functions transitions and affordances offer but validation does not.
var relationFuncHints = map[string]string{
	"has_relation": "use related(entity, '<relation>') to test that an edge exists",
	"count_relations": "use related(entity, '<relation>') to test that an edge exists, " +
		"or the rule's relations: block (min, max, where) to bound a count",
}

// withConditionHint adds the replacement to an unknown-function error for a
// graph function validation does not offer.
func withConditionHint(err error) error {
	var ce *predicate.CompileError
	if !errors.As(err, &ce) {
		return err
	}
	for fn, hint := range relationFuncHints {
		if strings.Contains(ce.Reason, fmt.Sprintf("unknown function %q", fn)) {
			return fmt.Errorf("%w; %s is not available in validation conditions: %s", err, fn, hint)
		}
	}
	return err
}

// ruleTypes lists the entity types rule applies to, sorted so messages come
// out in a stable order.
func ruleTypes(meta *metamodel.Metamodel, rule *metamodel.ValidationRule) []string {
	if types := rule.TargetTypes(); types != nil {
		slices.Sort(types)
		return types
	}
	types := make([]string, 0, len(meta.Entities))
	for t := range meta.Entities {
		if rule.AppliesToType(t) {
			types = append(types, t)
		}
	}
	slices.Sort(types)
	return types
}
