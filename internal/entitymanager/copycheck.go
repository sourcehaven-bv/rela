package entitymanager

import (
	"context"
	"fmt"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// CopyChecker runs the validation rules a copy definition names under
// `guard.validations` (TKT-45B6U09) against the copy's source.
//
// The rules may run Lua: a bounded check of one entity on an explicit copy
// request, unlike `enforce: write`, which runs on every write of a type and
// so stays Lua-free. The implementation reads through the caller's gate, so
// a finding never names what the caller cannot read.
type CopyChecker interface {
	// CheckCopySource returns one finding per violation of rules. An error
	// means the check could not run, which refuses the copy.
	CheckCopySource(ctx context.Context, rules []metamodel.ValidationRule, src CopySource) ([]CopyFinding, error)
}

// CopySource is the source entity a copy writes from. Raw reports that
// Entity is the unredacted store row (a same-entity copy, or a deployment
// without a read gate), so the checker must redact it once for the caller;
// otherwise it was already read through the caller's gate.
type CopySource struct {
	Entity *entity.Entity
	Raw    bool
}

// CopyFinding is one violation that refuses a copy: the rule and the
// message shown to the caller. Unchecked marks a rule that could not be
// judged, such as a script error or a source property hidden from the
// caller, rather than one that found a problem.
type CopyFinding struct {
	Rule      string
	Message   string
	Unchecked bool
}

// CopyCheckError refuses a copy whose `guard.validations` found violations.
type CopyCheckError struct {
	Definition string
	Findings   []CopyFinding
}

func (e *CopyCheckError) Error() string {
	msgs := make([]string, 0, len(e.Findings))
	for _, f := range e.Findings {
		msgs = append(msgs, f.Rule+": "+f.Message)
	}
	return fmt.Sprintf("entitymanager: copy %q refused by its validations: %s",
		e.Definition, strings.Join(msgs, "; "))
}

// runCopyChecks applies the definition's `guard.validations` to the source
// the plan copies from. A definition naming rules with no checker wired
// fails closed.
func (ce *copyEngine) runCopyChecks(ctx context.Context, plan *copyPlan) error {
	names := plan.def.Guard.Validations
	if len(names) == 0 {
		return nil
	}
	if ce.checks == nil {
		return fmt.Errorf("entitymanager: copy %q names validation rules but no checker is wired", plan.name)
	}
	rules := make([]metamodel.ValidationRule, 0, len(names))
	for _, name := range names {
		rule, ok := metamodel.ValidationRuleNamed(ce.m.deps.Meta, name)
		if !ok {
			return fmt.Errorf("entitymanager: copy %q names the undeclared validation rule %q", plan.name, name)
		}
		rules = append(rules, *rule)
	}
	findings, err := ce.checks.CheckCopySource(ctx, rules, CopySource{Entity: plan.source, Raw: plan.sourceRaw})
	if err != nil {
		return fmt.Errorf("entitymanager: copy %q: checking its validations: %w", plan.name, err)
	}
	if len(findings) > 0 {
		return &CopyCheckError{Definition: plan.name, Findings: findings}
	}
	return nil
}
