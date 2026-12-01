package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Sourcehaven-BV/rela/internal/acl"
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
func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(data)
}

// writeJSONError writes a JSON error response.
func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// writeForbiddenIfACLDenied checks whether err is an ACL deny and, if so,
// emits the structured 403 body `{error, rule_kind, rule_id, reason}`
// (TKT-GN5LN). Returns true when the response has been written.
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
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error":     "forbidden",
		"rule_kind": fe.Decision.RuleKind,
		"rule_id":   fe.Decision.RuleID,
		"reason":    fe.Decision.Reason,
	})
	return true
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

// WriteV1Error writes the problem+json error every /api/v1 route answers.
func WriteV1Error(w http.ResponseWriter, r *http.Request, status int, errType, title, detail string) {
	writeV1Error(w, r, status, errType, title, detail)
}

// WriteJSON writes data as a 200 JSON response.
func WriteJSON(w http.ResponseWriter, data any) { writeJSON(w, data) }

// WriteJSONError writes the plain {"error": message} body the settings and
// theme routes answer with.
func WriteJSONError(w http.ResponseWriter, status int, message string) {
	writeJSONError(w, status, message)
}

// WriteInternalJSONError answers a 500 in the {"error": message} shape. The
// cause goes to the log, never to the client.
func WriteInternalJSONError(w http.ResponseWriter, r *http.Request, message string, err error) {
	writeInternalJSONError(w, r, message, err)
}
