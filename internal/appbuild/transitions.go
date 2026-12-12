package appbuild

import (
	"context"
	"fmt"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/validator"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// transitionGuard adapts the ACL to the [transitions.PermissionGuard] the transition
// enforcer needs. It answers "does the ctx principal hold `permission` for the
// subject entity" using the SUBJECT-AWARE resolver
// ([acl.Request.HoldsPermissionForEntity]) — so a permission conferred by an
// ownership relation to the subject is honored, not just global grants.
//
// Served-vs-inert lives here, and the distinction is deliberate (RR-UOBUC):
//
//   - No policy configured (NopACL / no acl.yaml): the policy is nil. The
//     guard is inert — it allows — matching the "no principal → no authorization
//     to enforce" tier rule (direct CLI writes, demos).
//   - A policy IS configured (Declarative) but no [acl.Request] is on the
//     context: this is a misconfiguration (a served path that lost its
//     Request-attach middleware, or a background job reusing a bare ctx). The
//     guard fails CLOSED — it denies — because a policy-backed deployment must
//     not silently open a governed transition just because plumbing broke. This
//     matches the rest of the ACL's fail-closed posture (the router 500s on an
//     unresolved principal; role walks abort rather than over-grant).
//
// policy is the policy-backed evaluator, or nil when no policy is configured.
// Nil: accepted — it selects the inert tier described above.
type transitionGuard struct{ policy *acl.Declarative }

func (g transitionGuard) HoldsPermission(ctx context.Context, subjectID, permission string) bool {
	req, inert := requestFor(ctx, g.policy)
	if req == nil {
		return inert
	}
	return req.HoldsPermissionForEntity(ctx, subjectID, permission)
}

// requestFor returns the [acl.Request] the operation's edge attached for d.
// With no policy (d nil) it returns (nil, true): the caller is inert and
// allows. With a policy but no usable Request (none attached, or one for
// another principal or Declarative) it returns (nil, false): the caller fails
// closed. [acl.Declarative.RequestFrom] does the checks, so these adapters
// fail closed the same way the write gate does.
func requestFor(ctx context.Context, d *acl.Declarative) (*acl.Request, bool) {
	if d == nil {
		return nil, true
	}
	req, err := d.RequestFrom(ctx)
	if err != nil {
		return nil, false
	}
	return req, false
}

// transitionGraph adapts the store to the [transitions.GraphLookup] a `when:`
// precondition needs (has_relation / count_relations). One outgoing scan per
// evaluation answers both host functions.
type transitionGraph struct{ st store.Store }

func (g transitionGraph) OutgoingCounts(ctx context.Context, fromID string) map[string]int {
	counts := map[string]int{}
	for rel, err := range g.st.ListRelations(ctx, store.RelationQuery{
		From: fromID, Direction: store.DirectionOutgoing,
	}) {
		if err != nil {
			return counts
		}
		counts[rel.Type]++
	}
	return counts
}

// TransitionWiring bundles the compiled state machines and the collaborators
// the entitymanager needs to enforce them. Returned by [BuildTransitionWiring] so
// every wiring site (production assemble + test fixtures) builds the enforcer
// the same way.
type TransitionWiring struct {
	Enforcer *transitions.Transitions
	Guard    transitions.PermissionGuard
	Graph    transitions.GraphLookup

	// ReadGate and Visibility are the COPY path's two read gates. They live
	// here rather than beside the copy code because they share this bundle's
	// single job: give every wiring site one way to build the collaborators,
	// so a site cannot silently omit one.
	//
	// They were previously assembled inline in buildEntityManager and
	// hand-copied into the test fixture, which is how the fixture came to
	// pass a policy-backed ACL with both gates nil — the exact
	// forgotten-wiring state entitymanager.New now refuses (#1437).
	//
	// Nil: never — BuildTransitionWiring always populates both. Their POSTURE
	// follows resolvedACL (inert without a policy, fail-closed with one),
	// which is what keeps the no-policy CLI case working without leaving a
	// nil for a wiring site to inherit by accident.
	ReadGate   entitymanager.CopyReadGate
	Visibility entitymanager.CopyReader
}

// CompileHeadlessFlows compiles the transitions of meta into headless flows,
// with `related(...)` in `when:` answered from the raw store st. Boot, the
// schema check, the transition wiring and `rela flow show` all go through it,
// so they load the same machines. The data-entry affordance resolver compiles
// its own copy with its own binder (see httpapi's affordances_stub.go).
//
// A `when:` related() reads the raw store on both sides: enforcement is a
// write-path decision, and Performable must agree with it (TKT-205V2N).
func CompileHeadlessFlows(meta *metamodel.Metamodel, st store.Store) (*transitions.Transitions, error) {
	return transitions.CompileTransitions(meta, transitions.WithTransitionTraversals(ungatedBinder(meta, st)))
}

// BuildTransitionWiring builds the executable state machines from the metamodel
// and the wiring collaborators the entitymanager needs. A metamodel with no
// transitions yields an empty (no-op) enforcer. Returns an error when a
// machine is malformed or a copy guard names a rule that cannot be evaluated
// on its source face (surfaced at boot). Exported so test fixtures wire the
// enforcer through the same path as production.
//
// resolvedACL determines the guard's fail-closed posture: when it is a
// policy-backed [*acl.Declarative], a served write that is missing its
// [acl.Request] is denied rather than allowed (RR-UOBUC). With NopACL /
// ReadOnlyACL there is no policy, so the guard stays inert.
func BuildTransitionWiring(meta *metamodel.Metamodel, st store.Store, resolvedACL acl.ACL) (TransitionWiring, error) {
	if problems := validator.CopyGuardProblems(meta); len(problems) > 0 {
		return TransitionWiring{}, fmt.Errorf("copy guards: %s", strings.Join(problems, "; "))
	}
	set, err := CompileHeadlessFlows(meta, st)
	if err != nil {
		return TransitionWiring{}, err
	}
	declarative, _ := resolvedACL.(*acl.Declarative)
	// The cross-entity copy reads its source through the caller's FIELD
	// redaction too — the same redactor the API read path uses, so a
	// `visible:`-hidden property cannot travel into a new entity.
	copyRedactor, err := buildFieldRedactor(meta, st, declarative)
	if err != nil {
		return TransitionWiring{}, fmt.Errorf("copy redactor: %w", err)
	}
	return TransitionWiring{
		Enforcer:   set,
		Guard:      transitionGuard{policy: declarative},
		Graph:      transitionGraph{st: st},
		ReadGate:   copyReadGate{policy: declarative},
		Visibility: copyVisibility{st: st, redact: copyRedactor, policy: declarative},
	}, nil
}

// copyReadGate answers "may this principal READ the copy's source", the first
// of authorizeCopy's three checks (TKT-WRLDAPI item 5).
//
// # Same shape and same tiering as [transitionGuard], deliberately
//
// It resolves the [acl.Request] from the context per call, because the gate is
// per-PRINCIPAL while Deps is built once at startup. The three tiers match:
//
//   - No policy at all: inert, permits. Every other read on such a deployment
//     is raw too (CLI, demos), so gating this one would be theater.
//   - A policy IS configured but no Request is on the context: FAIL CLOSED.
//     That is a served path that lost its Request-attach middleware, or a
//     background job on a bare ctx — a policy-backed deployment must not open
//     a governed read because plumbing broke.
//
// # Why this had to be wired at all
//
// Before item 5 nothing in appbuild set any Copy* dep, so entitymanager's
// `CopyReadGate` was nil in EVERY deployment — while its own godoc says "what
// it must never be is absent on a deployment that HAS a policy". A copy's
// source read then took the no-policy branch, so an unguarded cross-entity
// copy read with no row gate and no redaction.
//
// policy follows [transitionGuard]. Nil: accepted — no policy, inert.
type copyReadGate struct{ policy *acl.Declarative }

func (g copyReadGate) PermitsReadFace(
	ctx context.Context, entityType, entityID string, face entity.Face,
) (bool, error) {
	req, inert := requestFor(ctx, g.policy)
	if req == nil {
		return inert, nil
	}
	return req.PermitsReadFace(ctx, entityType, entityID, face)
}

// copyVisibility is the CALLER'S read gate for CROSS-ENTITY copies: it returns
// the source as that principal may see it, so a redacted field cannot travel
// into an entity with a different audience (design doc §9.2).
//
// Same-entity copies deliberately do NOT use this — they run elevated, because
// hidden fields belong to the same entity under the same policy, and routing
// them through a redacting read would destroy the fields the principal cannot
// see (the read-modify-write bug the codebase forbids everywhere).
//
// Nil-Request tiering matches [copyReadGate]: inert without a policy, and with
// a policy present but no Request it reports NOT FOUND rather than handing back
// an ungated entity — the fail-closed direction for a read.
//
// It is the caller's gate in all three respects a read gate has: the ROW
// (PermitsRead), the FACE (a `type@face` grant that excludes the source face
// is a miss), and the FIELDS (`visible:` redaction through the same
// [visibility.FieldRedactor] the API's read path uses). An earlier cut did
// only the row and read the default face raw, so a cross-entity copy from a
// non-bare face read the wrong face, and `visible:`-hidden properties
// traveled into the new entity — the exact bypass this form exists to
// prevent, and one the unit tests could not see because they injected a
// redacting fake.
type copyVisibility struct {
	st     store.Store
	redact visibility.FieldRedactor
	policy *acl.Declarative // Nil: accepted — no policy, inert; see [copyReadGate]
}

func (v copyVisibility) Get(
	ctx context.Context, entityType, id string, face entity.Face,
) (*entity.Entity, bool, error) {
	req, inert := requestFor(ctx, v.policy)
	if req == nil {
		if !inert {
			// Fail closed: absent rather than ungated. Indistinguishable from
			// a genuine miss, which is what every read gate here promises.
			return nil, false, nil
		}
		e, err := v.st.GetEntity(ctx, entity.Ref{ID: id, Face: face})
		if err != nil {
			return nil, false, nil //nolint:nilerr // a miss is not-found, matching the gated path
		}
		return e, true, nil
	}
	permitted, err := req.PermitsReadFace(ctx, entityType, id, face)
	if err != nil {
		return nil, false, err
	}
	if !permitted {
		return nil, false, nil
	}
	e, err := v.st.GetEntity(ctx, entity.Ref{ID: id, Face: face})
	if err != nil {
		return nil, false, nil //nolint:nilerr // a miss is not-found
	}
	// Redact also names the hidden fields in Redacted, which the task-item
	// converter refuses on whether or not a value is stored.
	return visibility.Redact(ctx, v.redact, e), true, nil
}
