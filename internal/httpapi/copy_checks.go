package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/validator"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// copyCheckTimeout bounds all rules of one copy together. The copy holds the
// target's attachment lock while they run.
const copyCheckTimeout = 10 * time.Second

// maxCopyFindings and maxCopyFindingRunes bound the refusal a copy returns:
// a rule may report one message per related entity, and a source can relate
// to thousands.
const (
	maxCopyFindings     = 50
	maxCopyFindingRunes = 300
)

// maxCopyLogRunes bounds one error in the server log. A caller can repeat the
// copy, and an error can quote a value of the source.
const maxCopyLogRunes = 1000

// entityRuleChecker runs one validation rule against one entity.
type entityRuleChecker interface {
	CheckEntity(ctx context.Context, rule metamodel.ValidationRule, e *entityPkg.Entity) validator.RuleResult
}

// copyRuleChecker is the [entitymanager.CopyChecker] of the HTTP copy
// surface (TKT-45B6U09). It runs the rules through the request-path
// validator, whose reads, traversals and relation counts go through the
// caller's gate, and redacts a raw source once before the rules see it. A
// finding therefore names only entities and values the caller can read.
//
// The validator is late-bound because [wireValidation] rebuilds it when the
// worlds are set.
type copyRuleChecker struct {
	rules    func() entityRuleChecker
	redactor visibility.FieldRedactor
}

var _ entitymanager.CopyChecker = copyRuleChecker{}

// newCopyRuleChecker builds the checker over app's request-path validator.
func newCopyRuleChecker(app *App) copyRuleChecker {
	return copyRuleChecker{
		rules:    func() entityRuleChecker { return app.ruleChecker },
		redactor: appRedactor(app),
	}
}

// CheckCopySource implements [entitymanager.CopyChecker]. A rule that could
// not run is an unchecked finding, so the copy is refused; its details go to
// the log because script errors carry source paths and lines. A source with a
// property hidden from the caller is not judged at all: a rule reading the
// hidden value would see it as absent, which can make it pass.
func (c copyRuleChecker) CheckCopySource(
	ctx context.Context, rules []metamodel.ValidationRule, src entitymanager.CopySource,
) ([]entitymanager.CopyFinding, error) {
	checker := c.rules()
	if checker == nil || src.Entity == nil {
		return nil, errors.New("copy validations: no validator or no source")
	}
	e := src.Entity
	if src.Raw {
		e = visibility.Redact(ctx, c.redactor, e)
	}
	if len(e.Redacted) > 0 {
		return uncheckedFindings(rules, "The rule %q could not be checked: part of the source is hidden from you."), nil
	}
	ctx, cancel := context.WithTimeout(ctx, copyCheckTimeout)
	defer cancel()
	var out []entitymanager.CopyFinding
	for _, rule := range rules {
		res := checker.CheckEntity(ctx, rule, e)
		out = append(out, copyFindings(rule, res)...)
		if res.HasErrors() {
			logRuleFailures(rule.Name, e.ID, res.RuleFailures)
			out = append(out, uncheckedFindings([]metamodel.ValidationRule{rule},
				"The rule %q could not be checked.")...)
		}
	}
	return boundFindings(out), nil
}

// logRuleFailures writes why rule could not judge the copy source id to the
// server log, one line per script error. The caller gets none of it.
func logRuleFailures(rule, id string, f validator.RuleFailures) {
	for _, se := range f.ScriptErrors {
		path := se.Path
		if se.LuaPath != "" {
			path = se.LuaPath
		}
		slog.Warn("dataentry: copy validation script failed", "rule", rule, "entity", id,
			"path", path, "line", se.LuaLine, "error", truncateRunes(se.LuaMessage, maxCopyLogRunes))
	}
	if len(f.LoadErrors) > 0 || len(f.Unread) > 0 {
		slog.Warn("dataentry: copy validation rule could not run", "rule", rule, "entity", id,
			"load_errors", truncateRunes(fmt.Sprint(f.LoadErrors), maxCopyLogRunes), "unread_rows", len(f.Unread))
	}
}

// boundFindings caps the number of findings and the length of each message.
// The findings past the cap become one summary line, so the refusal stays a
// refusal and the caller learns that more problems exist.
func boundFindings(in []entitymanager.CopyFinding) []entitymanager.CopyFinding {
	out := make([]entitymanager.CopyFinding, 0, min(len(in), maxCopyFindings+1))
	for i, f := range in {
		if i == maxCopyFindings {
			out = append(out, entitymanager.CopyFinding{
				Rule: f.Rule, Message: fmt.Sprintf("%d more problems are not shown.", len(in)-i),
			})
			break
		}
		f.Message = truncateRunes(f.Message, maxCopyFindingRunes)
		out = append(out, f)
	}
	return out
}

// truncateRunes cuts s to limit runes and marks the cut.
func truncateRunes(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return s
}

// uncheckedFindings returns one unchecked finding per rule, with format
// applied to the rule's name.
func uncheckedFindings(rules []metamodel.ValidationRule, format string) []entitymanager.CopyFinding {
	out := make([]entitymanager.CopyFinding, 0, len(rules))
	for _, rule := range rules {
		out = append(out, entitymanager.CopyFinding{
			Rule: rule.Name, Message: fmt.Sprintf(format, rule.Name), Unchecked: true,
		})
	}
	return out
}

// copyFindings turns a rule's violations into findings. A violation's own
// message wins; a rule without one is shown by its description.
func copyFindings(rule metamodel.ValidationRule, res validator.RuleResult) []entitymanager.CopyFinding {
	out := make([]entitymanager.CopyFinding, 0, len(res.Violations))
	for _, v := range res.Violations {
		msg := v.Message
		if msg == "" {
			msg = rule.Description
		}
		if msg == "" {
			msg = fmt.Sprintf("The rule %q is not met.", rule.Name)
		}
		out = append(out, entitymanager.CopyFinding{Rule: rule.Name, Message: msg})
	}
	return out
}
