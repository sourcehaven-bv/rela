package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// --- JSON API types ---
// JSON shapes for the data-entry API (analysis results).
// The legacy /api/ entity/relation CRUD surface was removed (TKT-N26KLB);
// the live v1 API lives in api_v1.go.

// APIAnalysisResult is the JSON representation of analysis results.
type APIAnalysisResult struct {
	Errors   int            `json:"errors"`
	Warnings int            `json:"warnings"`
	Issues   []APIIssue     `json:"issues"`
	ByCheck  map[string]int `json:"byCheck"`

	// TruncatedChecks names the checks that found more issues than they
	// returned, so the UI can mark those lists as incomplete (TKT-1ESTYJ).
	//
	// Per-CHECK rather than one global flag: "duplicates is truncated" is
	// actionable where "something was truncated" is not, and the response
	// is a flat issue list, so the section-level flag would otherwise be
	// lost. Empty (omitted) when every check reported in full.
	//
	// Counts in ByCheck are counts of RETURNED issues; for a truncated
	// check that is the cap, not the true total, which is deliberately
	// not computed.
	TruncatedChecks []string `json:"truncatedChecks,omitempty"`
}

// APIIssue is the JSON representation of a single analysis issue.
type APIIssue struct {
	EntityID string `json:"entityId"`
	// Face names the row for a per-face finding (BUG-95W7MV).
	Face       string `json:"face,omitempty"`
	EntityType string `json:"entityType"`
	Title      string `json:"title,omitempty"`
	Message    string `json:"message"`
	Severity   string `json:"severity"` // "error" or "warning"
	CheckType  string `json:"checkType"`

	// RuleMessage is the per-entity explanation a Lua validation rule
	// returned for this entity, shown alongside (never instead of)
	// Message, which stays the rule's own description. Absent
	// (omitempty) on every row that is not a Lua-rule violation.
	RuleMessage string `json:"ruleMessage,omitempty"`

	// Detail carries optional structured specifics about why the issue
	// fired, beyond the flat Message. For content required-headers
	// violations it holds the missing exact headers. Absent (omitempty)
	// on rows with no structured detail; the frontend reveals it in an
	// expandable detail row under the message.
	Detail []string `json:"detail,omitempty"`

	// ScriptError carries the structured Lua-failure envelope for
	// validation script-error rows. Absent (omitempty) on every
	// other row. The frontend uses presence as the discriminator:
	// rows with scriptError open the ScriptErrorDialog instead of
	// navigating to an entity. Same loopback gating as the
	// action-surface envelope (security.AllowFullScriptDetail).
	ScriptError *ScriptErrorEnvelope `json:"scriptError,omitempty"`
}

// writeJSON writes a JSON response with 200 OK status.
func writeJSON(w http.ResponseWriter, data any) { uihost.WriteJSON(w, data) }

// writeJSONError writes a JSON error response.
func writeJSONError(w http.ResponseWriter, status int, message string) {
	uihost.WriteJSONError(w, status, message)
}

// writeForbiddenIfACLDenied checks whether err is an ACL deny and, if so,
// answers 403 with [writeForbiddenProblem]. Returns true when the response has been written.
// Every handler that calls a manager write must call this before its generic
// 500 path. A deny that no rule decided is not a 403; see
// [writeIdentityFaultDeny].
func writeForbiddenIfACLDenied(w http.ResponseWriter, r *http.Request, err error) bool {
	var fe *acl.ForbiddenError
	if !errors.As(err, &fe) {
		return false
	}
	if writeIdentityFaultDeny(w, r, fe) {
		return true
	}
	writeForbiddenProblem(w, r, fe.Decision.RuleKind, fe.Decision.RuleID, fe.Decision.Reason)
	return true
}

// writeForbiddenProblem answers 403 as a problem document of type
// forbidden. The reason is the detail; rule_kind and rule_id name the
// config-declared rule that refused. Config is not secret, so naming the
// rule is allowed. An entity the caller may not read is answered with the
// uniform 404 before any rule runs, so no caller reaches this for it.
func writeForbiddenProblem(w http.ResponseWriter, r *http.Request, ruleKind, ruleID, reason string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(forbiddenProblem(r, ruleKind, ruleID, reason))
}

// forbiddenProblem is the problem document of a 403 forbidden.
func forbiddenProblem(r *http.Request, ruleKind, ruleID, reason string) v1.Error {
	return v1.Error{
		Type: "https://rela.dev/errors/forbidden", Title: "Forbidden", Status: http.StatusForbidden,
		Detail: reason, Instance: r.URL.Path, RuleKind: ruleKind, RuleID: ruleID,
	}
}

// writeIdentityFaultDeny answers a deny that no rule decided, and reports
// whether it wrote a response. Every handler that maps an
// [acl.ForbiddenError] calls it before writing its own 403;
// TestForbiddenMappersHandleIdentityFaults enforces that.
//
// It judges [acl.Decision.Cause] only, never the rest of the error chain:
//
//   - [acl.ErrNoIdentity]: the write found no bound identity. The answer is
//     the 401 from [writeNoIdentity].
//   - [acl.ErrIdentityMismatch] or [acl.ErrForeignIdentity]: the server
//     attached a Request for another principal or policy. That is a server
//     fault, so the answer is a 500.
func writeIdentityFaultDeny(w http.ResponseWriter, r *http.Request, fe *acl.ForbiddenError) bool {
	cause := fe.Decision.Cause
	switch {
	case errors.Is(cause, acl.ErrNoIdentity):
		return writeNoIdentity(w, r, cause)
	case errors.Is(cause, acl.ErrIdentityMismatch), errors.Is(cause, acl.ErrForeignIdentity):
		writeInternalError(w, r, "acl_identity_mismatch", "ACL request identity mismatch", fe)
		return true
	}
	return false
}
