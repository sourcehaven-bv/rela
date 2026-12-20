// Package acl provides principal-aware authorization for entity and
// relation writes. It is consulted by [entitymanager.Manager] before
// every write and (in future PRs) by read paths in the data-entry
// server and MCP transport.
//
// The contract is one method on the [ACL] interface. Three sibling
// implementations live in this package:
//
//   - [NopACL] allows every write. Default when no acl.yaml is present.
//   - [ReadOnlyACL] denies every write with a fixed Decision. Wired by
//     `rela-server --read-only` for demos, maintenance, and observe-only
//     deployments.
//   - Declarative (PR 2): policy-driven implementation reading roles
//     and assignments from acl.yaml.
//
// Manager always calls [ACL.AuthorizeWrite] before any store mutation;
// on deny it returns [*ForbiddenError] and records a `denied-write`
// audit row. The data-entry HTTP handler maps that error to a
// structured 403 response.
//
// # Request pipeline
//
// One write call moves through these steps:
//
//	     ┌────────────┐  WriteRequest{Op, Subject}
//	     │  caller    │ ─────────────────────────────────┐
//	     └────────────┘                                  │
//	                                                     ▼
//	┌───────────────────┐  IdentityResolver.Resolve(ctx, p)
//	│  request edge     │ ───────────────────────▶ Identity
//	│  (HTTP, MCP, CLI) │                          (principal + member-of closure)
//	└───────────────────┘                                │
//	                                                     │ ForIdentity
//	┌───────────────────┐                         ┌──────▼──────┐
//	│  *Declarative     │ ───────────────────────▶│  *Request   │
//	│  (policy + graph) │      WithRequest(ctx)   │  (per-call) │
//	└───────────────────┘                         └──────┬──────┘
//	                                                     │
//	                                                     │ AuthorizeWrite
//	                                                     ▼
//	                                          ┌────────────────────┐
//	                                          │     Decision       │
//	                                          │ Allow/RuleKind/    │
//	                                          │ RuleID/Reason/     │
//	                                          │ Attributions       │
//	                                          └────────────────────┘
//
// Identity resolution is an explicit step at the request edge. The edge
// resolves the principal once (the `principal_property` lookup and the
// member-of walk), opens a [*Request] with [Declarative.ForIdentity], and
// attaches it with [WithRequest]. A Request is per-call and not
// goroutine-safe. Its global roles are a pure function of the [Identity]
// and the policy. Downstream evaluation reads it with
// [Declarative.RequestFrom] and fails closed when it is absent; nothing
// below the edge resolves a principal.
package acl

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// ACL gates writes. Implementations decide whether a [WriteRequest]
// from the principal carried on ctx is allowed, and explain *why* in
// the returned [Decision] so the deny path is debuggable end-to-end
// (audit log, HTTP 403 body, server logs).
type ACL interface {
	AuthorizeWrite(ctx context.Context, req WriteRequest) Decision
}

// WriteRequest describes the operation an ACL is being asked to
// authorize. The caller (typically [entitymanager.Manager]) names the
// verb in Op and the target in Subject — either an [EntitySubject] or
// a [RelationSubject].
//
// Subject is required: a nil Subject is a programmer error and panics.
// The legacy EntityType/RelationType string fields were removed
// (RR-X1TE) so callers cannot accidentally request authz with a half-
// populated request that bypasses the unstamped-principal check.
type WriteRequest struct {
	Op      Op
	Subject Subject
}

// Op identifies the verb being requested.
type Op string

// Op constants — stable wire contract; surfaces in audit summaries and
// HTTP 403 bodies.
const (
	OpCreate  Op = "create"
	OpUpdate  Op = "update"
	OpDelete  Op = "delete"
	OpRename  Op = "rename"
	OpConvert Op = "convert"
)

// ops is every write Op, in the order [Ops] returns them.
var ops = [...]Op{OpCreate, OpUpdate, OpDelete, OpRename, OpConvert}

// Ops returns every write Op, as a fresh slice the caller may keep. [Verbs] is
// built from it, so a new Op is also a new [Verb] for every consumer that
// enumerates the verbs.
func Ops() []Op {
	return slices.Clone(ops[:])
}

// Valid reports whether o is one of [Ops].
func (o Op) Valid() bool {
	for _, known := range ops {
		if o == known {
			return true
		}
	}
	return false
}

// Decision is the ACL's answer plus enough context to debug a deny.
// Every deny names the rule that fired (RuleKind + RuleID) — opaque
// denials are unsupportable at scale (the AWS IAM lesson).
type Decision struct {
	Allow bool

	// RuleKind classifies the gate that fired. Stable values:
	// "role-grant" (a role's write list either matched or didn't),
	// "delegate-permission" (a role-relation requires a permission
	// the principal doesn't hold), "read-only" (ReadOnlyACL).
	RuleKind string

	// RuleID identifies the specific rule within RuleKind. Role name
	// for role-grant, permission name for delegate-permission,
	// "read-only-acl" for read-only. "-" when no rule applied
	// (deny by default).
	RuleID string

	// Reason is the human-readable explanation. Constructed by the
	// ACL; never contains raw policy data so 403 bodies don't leak
	// the full effective-role set.
	Reason string

	// Attributions carries the full (role, source) set the resolver
	// considered. Audit consumers read this to record the attribution
	// chain server-side; the wire 403 path ([ForbiddenError.Error])
	// deliberately ignores it so deny bodies don't leak the principal's
	// role/group topology to unauthorized callers. May be empty when
	// the deny short-circuited before role resolution (e.g.
	// delegate-permission gate) or when the implementation is one of
	// the constant deciders ([NopACL], [ReadOnlyACL]).
	Attributions []RoleAttribution

	// Cause is the sentinel behind a deny that no rule decided: the
	// operation had no usable [Request] ([ErrNoIdentity],
	// [ErrIdentityMismatch], [ErrForeignIdentity]). [ForbiddenError]
	// unwraps to it, so an HTTP edge can tell "not authenticated" or "wiring
	// fault" from a policy deny with [errors.Is]. Nil for every rule-based
	// decision.
	Cause error
}

// ErrForbidden is the sentinel that [ForbiddenError] reports via
// [errors.Is]. Use it in `errors.Is(err, acl.ErrForbidden)` checks at
// the HTTP boundary.
var ErrForbidden = errors.New("forbidden")

// ForbiddenError wraps a deny [Decision] so callers can surface
// RuleKind / RuleID / Reason. Returned by [entitymanager.Manager]
// from every write entry point on deny.
type ForbiddenError struct {
	Decision Decision
}

func (e *ForbiddenError) Error() string {
	return fmt.Sprintf("forbidden: %s (rule_kind=%s rule_id=%s)",
		e.Decision.Reason, e.Decision.RuleKind, e.Decision.RuleID)
}

// Is reports whether target is [ErrForbidden]. Lets callers write
// `errors.Is(err, acl.ErrForbidden)` without knowing the concrete
// error type.
func (e *ForbiddenError) Is(target error) bool {
	return target == ErrForbidden
}

// Unwrap returns [Decision.Cause], so `errors.Is(err, acl.ErrNoIdentity)`
// holds for a write denied because no identity was bound.
func (e *ForbiddenError) Unwrap() error {
	return e.Decision.Cause
}

// IsAuthorizationDenial lets a cascade stop without depending on the policy engine.
func (*ForbiddenError) IsAuthorizationDenial() bool { return true }
