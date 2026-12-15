package validation

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
)

// CheckGuard is [Service.CheckRule] for one entity when the result decides
// whether a write goes ahead. It reports the rule as not run where CheckRule
// passes over the entity without judging it: see guardGaps.
func (s *Service) CheckGuard(ctx context.Context, rule metamodel.ValidationRule, e *entity.Entity) Result {
	res := s.CheckRule(ctx, rule, []*entity.Entity{e}, nil)
	for _, gap := range s.guardGaps(rule, e, res.nilSelector) {
		res.LoadErrors = append(res.LoadErrors, LoadError{RuleName: rule.Name, Message: fmt.Sprintf("on %q: %s", e.ID, gap)})
	}
	return res
}

// guardGaps lists why rule did not really judge e:
//   - the rule is not about e's type or face;
//   - a clause or condition reads a value that is not of the declared type,
//     which reads as empty (see [predicatefns.EntityRecord]);
//   - `when_condition:` stopped at an absent value (nilSelector) although it
//     also reads a property e has, so `a > 5 or b == 'x'` was not decided.
func (s *Service) guardGaps(rule metamodel.ValidationRule, e *entity.Entity, nilSelector bool) []string {
	if !rule.AppliesToType(e.Type) || !ruleAppliesToFace(rule, s.declaredFaceOf(e)) {
		return []string{"the rule does not apply to this type or face"}
	}
	var gaps []string
	off, err := s.offTypeReads(rule, e)
	if err != nil {
		gaps = append(gaps, err.Error())
	}
	if len(off) > 0 {
		gaps = append(gaps, "the value is not of the declared type: "+strings.Join(off, ", "))
	}
	if nilSelector && s.readsSetProperty(e, rule.WhenCondition) {
		gaps = append(gaps, "when_condition reads a property that is empty")
	}
	return gaps
}

// readsSetProperty reports whether the condition src reads a property e sets,
// or the entity as a whole.
func (s *Service) readsSetProperty(e *entity.Entity, src string) bool {
	prog, err := s.evaluator().Compile(e.Type, src)
	if err != nil || prog.UsesWhole(predicatefns.VarEntity) {
		return true
	}
	return slices.ContainsFunc(prog.Attributes(predicatefns.VarEntity), func(name string) bool {
		return !metamodel.IsEmptyValue(e.Properties[name])
	})
}

// offTypeReads lists the properties rule's clauses and conditions read on e
// whose stored value is set but not of the declared type, in name order.
func (s *Service) offTypeReads(rule metamodel.ValidationRule, e *entity.Entity) ([]string, error) {
	def, ok := s.deps.Meta.GetEntityDef(e.Type)
	if !ok {
		return nil, fmt.Errorf("unknown entity type %q", e.Type)
	}
	reads := map[string]bool{}
	for _, clauses := range [][]string{rule.When, rule.Then} {
		filters, err := filter.ParseAll(clauses)
		if err != nil {
			return nil, err
		}
		for _, f := range filters {
			reads[f.Property] = true
		}
	}
	for _, src := range []string{rule.WhenCondition, rule.ThenCondition} {
		if src == "" {
			continue
		}
		prog, err := s.evaluator().Compile(e.Type, src)
		if err != nil {
			return nil, err
		}
		for _, name := range prog.Attributes(predicatefns.VarEntity) {
			reads[name] = true
		}
	}
	var off []string
	for _, name := range slices.Sorted(maps.Keys(reads)) {
		if prop, ok := def.Properties[name]; ok && predicatefns.OffType(s.deps.Meta, &prop, e.Properties[name]) {
			off = append(off, name)
		}
	}
	return off, nil
}

// guardProblems reports each copy whose guard names a rule that
// [whenExcludes] leaves out for the type the copy reads. The rule would never
// run there, so the guard would let every copy through.
func guardProblems(meta *metamodel.Metamodel, ev *predicatefns.Evaluator) []string {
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
			when, err := filter.ParseAll(rule.When)
			if err == nil && whenExcludes(ev, rule, from.Type, when) {
				problems = append(problems, fmt.Sprintf("copy %q: guard.validations: %q never runs on %q: "+
					"its when: names a property the type does not declare", name, ruleName, from.Type))
			}
		}
	}
	return problems
}
