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
// whether a write goes ahead. It also reports the rule as not run when a
// clause or condition reads a property whose stored value is not of the
// declared type. Such a value reads as empty (see [predicatefns.EntityRecord]),
// so `amount>1000` would not apply to an amount of "5.000".
func (s *Service) CheckGuard(ctx context.Context, rule metamodel.ValidationRule, e *entity.Entity) Result {
	res := s.CheckRule(ctx, rule, []*entity.Entity{e}, nil)
	off, err := s.offTypeReads(rule, e)
	if err != nil {
		res.LoadErrors = append(res.LoadErrors, LoadError{RuleName: rule.Name, Message: err.Error()})
	}
	if len(off) > 0 {
		res.LoadErrors = append(res.LoadErrors, LoadError{RuleName: rule.Name, Message: fmt.Sprintf(
			"on %q: the value is not of the declared type: %s", e.ID, strings.Join(off, ", "))})
	}
	return res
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

// excludedGuards reports each copy whose guard names a rule that
// [whenExcludes] leaves out for the type the copy reads. The rule would never
// run there, so the guard would let every copy through.
func excludedGuards(meta *metamodel.Metamodel, ev *predicatefns.Evaluator) []string {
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
