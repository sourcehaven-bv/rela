package validation

import (
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
)

// Kinds of [RuleError].
const (
	// ErrorKindLoad is a rule that did not run: its config or script could
	// not be loaded or compiled.
	ErrorKindLoad = "load"
	// ErrorKindScript is a Lua rule that failed on one entity.
	ErrorKindScript = "script"
	// ErrorKindNotChecked is a rule a caller could not run at all, such as
	// when its candidates could not be read.
	ErrorKindNotChecked = "not_checked"
)

// RuleError is one rule that did not run, or did not run on one entity,
// in the shape every machine-readable surface reports it.
type RuleError struct {
	Rule     string           `json:"rule"`
	Kind     string           `json:"kind"`
	EntityID string           `json:"entity_id,omitempty"`
	Message  string           `json:"message"`
	Script   *lua.ScriptError `json:"script,omitempty"`
}

// Errors lists the result's load and script errors and its unread rows as
// [RuleError] values, in that order. Nil when the result has none.
func (r Result) Errors() []RuleError {
	if !r.HasErrors() {
		return nil
	}
	out := make([]RuleError, 0, len(r.LoadErrors)+len(r.ScriptErrors)+len(r.Unread))
	for _, le := range r.LoadErrors {
		out = append(out, RuleError{Rule: le.RuleName, Kind: ErrorKindLoad, Message: le.Message})
	}
	for _, se := range r.ScriptErrors {
		out = append(out, RuleError{
			Rule: r.scriptRules[se], Kind: ErrorKindScript, EntityID: se.EntityID,
			Message: ScriptErrorMessage(se), Script: se,
		})
	}
	for _, u := range r.Unread {
		out = append(out, u.RuleError())
	}
	return out
}

// RuleError is u in the shape every machine-readable surface reports.
func (u UnreadRow) RuleError() RuleError {
	return RuleError{
		Rule: u.RuleName, Kind: ErrorKindNotChecked,
		EntityID: entity.FormatStateRef(u.EntityID, entity.Face(u.Face)),
		Message:  "the row's content could not be read (encrypted)",
	}
}

// ScriptErrorMessage is the one-line form of a Lua failure: its message,
// with the line it failed on when known.
func ScriptErrorMessage(se *lua.ScriptError) string {
	if se.LuaLine > 0 {
		return fmt.Sprintf("%s (line %d)", se.LuaMessage, se.LuaLine)
	}
	return se.LuaMessage
}

func (r *Result) addScriptErrors(rule string, ses ...*lua.ScriptError) {
	if len(ses) == 0 {
		return
	}
	if r.scriptRules == nil {
		r.scriptRules = make(map[*lua.ScriptError]string, len(ses))
	}
	for _, se := range ses {
		r.scriptRules[se] = rule
	}
	r.ScriptErrors = append(r.ScriptErrors, ses...)
}

func (r *Result) merge(o Result) {
	r.Violations = append(r.Violations, o.Violations...)
	r.LoadErrors = append(r.LoadErrors, o.LoadErrors...)
	r.Unread = append(r.Unread, o.Unread...)
	for _, se := range o.ScriptErrors {
		r.addScriptErrors(o.scriptRules[se], se)
	}
}
