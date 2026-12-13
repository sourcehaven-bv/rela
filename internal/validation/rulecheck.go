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
// A type that [whenExcludes] leaves out is skipped, as [Service.CheckRule]
// skips it. Every clause and condition must compile on each remaining type.
// A clause predicate cannot express ([predicatefns.ErrNotTranspilable])
// must instead pass [filter.CheckClause], the legacy matcher's own check.
// A copy guard may not name a rule that skips the type the copy reads.
func CheckRules(meta *metamodel.Metamodel) []string {
	ev := predicatefns.NewEvaluator(meta)
	problems := make([]string, 0, len(meta.Validations))
	for i := range meta.Validations {
		problems = append(problems, checkRule(meta, ev, &meta.Validations[i])...)
	}
	return append(problems, excludedGuards(meta, ev)...)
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
		def, ok := meta.GetEntityDef(typ)
		if !ok {
			add("entity_type: %q is not a declared entity type", typ)
			continue
		}
		if whenExcludes(ev, rule, typ, when) {
			continue
		}
		applies++
		for _, p := range checkClauses(meta, ev, typ, def, rule.When, when) {
			add("when: %s on %q: %s", p.clause, typ, p.reason)
		}
		for _, p := range checkClauses(meta, ev, typ, def, rule.Then, then) {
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

// whenExcludes reports whether the rule leaves typ out: the rule has no
// `entity_type:` and a `when:` clause names a property typ does not
// declare. [CheckRules] and [Service.CheckRule] both decide through it, so
// a type the load check skipped is never evaluated.
func whenExcludes(ev *predicatefns.Evaluator, rule *metamodel.ValidationRule, typ string, when []*filter.Filter) bool {
	if rule.TargetTypes() != nil {
		return false
	}
	for _, f := range when {
		if _, err := ev.CompileFilter(typ, []*filter.Filter{f}); errors.Is(err, predicatefns.ErrUnknownProperty) {
			return true
		}
	}
	return false
}

type clauseProblem struct {
	clause string
	reason string
}

// checkClauses compiles each parsed clause for typ; raw holds the clauses
// as written, in the same order.
func checkClauses(
	meta *metamodel.Metamodel, ev *predicatefns.Evaluator, typ string, def *metamodel.EntityDef,
	raw []string, filters []*filter.Filter,
) []clauseProblem {
	var problems []clauseProblem
	for i, f := range filters {
		_, err := ev.CompileFilter(typ, []*filter.Filter{f})
		if errors.Is(err, predicatefns.ErrNotTranspilable) {
			prop := def.Properties[f.Property]
			err = filter.CheckClause(f, &prop, meta)
		}
		if err != nil {
			problems = append(problems, clauseProblem{clause: fmt.Sprintf("%q", raw[i]), reason: err.Error()})
		}
	}
	return problems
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
