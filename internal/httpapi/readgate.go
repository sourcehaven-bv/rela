package httpapi

import (
	"context"
	"errors"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// readGate is the httpapi-package consumer-side interface for ACL
// read decisions. Centralizing the surface here means every read
// chokepoint (per-entity GET, ?include= filter, write-path 404 parity,
// and future list / sidebar / _position consumers) calls the same
// boolean rather than threading `acl.FromContext(ctx)` plus a
// nil-check plus a per-call switch through each handler.
//
// Three flavors of decision, all phrased as ACL permission questions:
//
//   - PermitsRead(ctx, type, id) — single-entity probe. Used by GET,
//     write paths, and per-id include checks.
//   - ReadableFacesMany(ctx, type, ids) — batched probe returning, per
//     id, the faces whose row passes the read verdict. Used by the
//     ?include= filter, the neighbor gates and every batch consumer.
//   - ReadQuery(ctx, type) — list-scope verdict. Used by the list
//     pipeline (scopedSortedEntities) to decide
//     between unfiltered (AllowAll), empty (DenyAll), and a composed
//     store.GraphQuery that selects the visible subset (TKT-VMD8).
//   - SearchScope(ctx, types) — the mixed-type search scope: ReadQuery
//     resolved over every metamodel type, shaped for
//     search.VisibleSearcher (TKT-BA8BSX). The gate owns the nop/ACL
//     distinction: the nop gate returns the wildcard-allow scope so
//     off-metamodel entities stay visible exactly as before ACL
//     existed, while the ACL gate emits per-type entries only — an
//     entity type the metamodel doesn't know fails closed.
//
// None of the methods verify existence — they answer "the policy
// permits reading this id IF it exists". Callers that need existence
// follow up with getEntity.
//
// The production impl (aclReadGate) wraps a per-request *acl.Request;
// the no-op impl (nopReadGate) is what handlers get when no ACL is
// configured.
type readGate interface {
	PermitsRead(ctx context.Context, entityType, entityID string) (bool, error)
	ReadableFacesMany(ctx context.Context, entityType string, ids []string) (acl.FaceVerdicts, error)
	ReadQuery(ctx context.Context, entityType string) acl.ReadQueryResult
	SearchScope(ctx context.Context, types []string) map[string]search.TypeScope
	// HoldsPermission reports whether the principal holds a global named
	// permission (e.g. acl.PermHistoryRead). Used to gate deleted-entity
	// history reads, which have no per-entity verdict to evaluate.
	HoldsPermission(ctx context.Context, perm string) bool
	// HoldsPermissionOnAnyEntity also counts a role the principal holds
	// through a role relation on any entity. Only gates that decide what to
	// render use it (permitsGatedUIElement); see
	// [acl.HoldsPermissionOnAnyEntity].
	HoldsPermissionOnAnyEntity(ctx context.Context, perm string) bool
	// PermitsWorld reports whether the principal may READ the named world
	// (TKT-DN37J2). Checked at `?world=` selection, BEFORE a world-resolved
	// reader is constructed; the per-entity gates above still run after, on
	// whatever the resolved world contains.
	//
	// The error is an INFRASTRUCTURE failure, not a denial — the two must
	// stay distinguishable, because a denial renders as an empty result
	// while an outage must not (RR-4TFZNL).
	PermitsWorld(ctx context.Context, world string) (bool, error)
}

// aclReadGate is the production implementation of readGate. Wraps a
// per-request *acl.Request constructed by attachACLRequest so the
// member-of cache is shared across every gate call in one HTTP
// request.
type aclReadGate struct {
	req *acl.Request
}

// newACLReadGate constructs an aclReadGate, rejecting a nil Request.
// The two production wiring sites (attachACLRequest, both branches)
// and any future caller MUST go through this constructor so a nil
// Request can never silently produce a gate that panics on use.
func newACLReadGate(r *acl.Request) (readGate, error) {
	if r == nil {
		return nil, errors.New("dataentry: newACLReadGate: acl.Request is nil")
	}
	return aclReadGate{req: r}, nil
}

func (g aclReadGate) PermitsRead(ctx context.Context, entityType, entityID string) (bool, error) {
	return g.req.PermitsRead(ctx, entityType, entityID)
}

func (g aclReadGate) ReadableFacesMany(
	ctx context.Context, entityType string, ids []string,
) (acl.FaceVerdicts, error) {
	return g.req.ReadableFacesMany(ctx, entityType, ids)
}

// ReadableFacesByType implements [visibility.BatchRowGate].
func (g aclReadGate) ReadableFacesByType(
	ctx context.Context, idsByType map[string][]string,
) (map[string]acl.FaceVerdicts, error) {
	return acl.ReadableFacesByType(ctx, g.req, idsByType)
}

func (g aclReadGate) ReadQuery(ctx context.Context, entityType string) acl.ReadQueryResult {
	return g.req.ReadQuery(ctx, entityType)
}

func (g aclReadGate) HoldsPermission(ctx context.Context, perm string) bool {
	return g.req.HoldsPermission(ctx, perm)
}

func (g aclReadGate) HoldsPermissionOnAnyEntity(ctx context.Context, perm string) bool {
	return acl.HoldsPermissionOnAnyEntity(ctx, g.req, perm)
}

func (g aclReadGate) PermitsWorld(ctx context.Context, world string) (bool, error) {
	return g.req.PermitsWorld(ctx, world)
}

// SearchScope maps per-type ReadQuery verdicts onto the
// search.TypeScope shape: AllowAll and Query verdicts become entries,
// each with the grant's face allowlist, DenyAll types are simply absent
// (absence IS the deny in the seam's fail-closed lookup), and no wildcard
// is ever emitted — an entity type outside the metamodel cannot be
// granted by a policy, so it must not be visible through search either.
func (g aclReadGate) SearchScope(ctx context.Context, types []string) map[string]search.TypeScope {
	scope := make(map[string]search.TypeScope, len(types))
	for _, typ := range types {
		rqr := g.req.ReadQuery(ctx, typ)
		switch {
		case rqr.AllowAll:
			scope[typ] = search.TypeScope{AllowAll: true, Faces: rqr.Faces}
		case rqr.Query != nil:
			scope[typ] = search.TypeScope{Query: rqr.Query, Faces: rqr.Faces}
		}
	}
	return scope
}

// nopReadGate answers "permitted" for every probe. It's the gate the
// handlers see under NopACL / ReadOnlyACL — the wire response shape
// is then byte-identical to today's pre-ACL behavior, which is what
// the NopACL regression test pins (TKT-VQGN AC6).
type nopReadGate struct{}

func (nopReadGate) PermitsRead(context.Context, string, string) (bool, error) {
	return true, nil
}

func (nopReadGate) ReadableFacesMany(context.Context, string, []string) (acl.FaceVerdicts, error) {
	return acl.UniformVerdicts(acl.AllFacesVerdict()), nil
}

func (nopReadGate) ReadQuery(context.Context, string) acl.ReadQueryResult {
	return acl.ReadQueryResult{AllowAll: true}
}

// HoldsPermission under no ACL grants every permission — consistent with the
// nop gate's allow-all posture (no policy configured ⇒ no restrictions), so
// deleted-entity history is readable exactly as it would be pre-ACL.
func (nopReadGate) HoldsPermission(context.Context, string) bool { return true }

// HoldsPermissionOnAnyEntity grants every permission, as HoldsPermission does.
func (nopReadGate) HoldsPermissionOnAnyEntity(context.Context, string) bool { return true }

// PermitsWorld under no ACL permits every world, matching every other
// method here: the nop gate is the "no policy loaded" case, where the
// operator has not asked for any gating at all. A world's CONTENTS are
// still whatever the world resolves to; this only decides selection.
func (nopReadGate) PermitsWorld(context.Context, string) (bool, error) { return true, nil }

// SearchScope under no ACL is the wildcard-allow scope — NOT one
// AllowAll entry per metamodel type. The difference is entities whose
// type is absent from the metamodel (permissive storage tolerates
// them): they were searchable before ACL existed and must stay so
// when no policy is configured (NopACL byte-parity, TKT-BA8BSX AC9).
func (nopReadGate) SearchScope(context.Context, []string) map[string]search.TypeScope {
	return map[string]search.TypeScope{search.WildcardType: {AllowAll: true}}
}

// traversalGate authorizes a caller-supplied relation traversal for the
// request's principal (TKT-CXQEV0). Separate from [readGate] because only the
// query-scope filter asks it; see [traversalGateFromContext].
type traversalGate interface {
	GateTraversal(ctx context.Context, candidateType string, hop acl.TraversalHop) (*store.RelationPredicate, error)
}

// GateTraversal delegates to the request, which applies the row gate, the
// field gate and the client ceiling per hop, and reads each gated endpoint
// in the request's world.
func (g aclReadGate) GateTraversal(
	ctx context.Context, candidateType string, hop acl.TraversalHop,
) (*store.RelationPredicate, error) {
	return g.req.GateTraversal(ctx, candidateType, worldScopeFrom(ctx), hop)
}

// GateTraversal under no ACL lowers the traversal ungated, matching this
// gate's ReadQuery answering AllowAll for every type.
func (nopReadGate) GateTraversal(_ context.Context, _ string, hop acl.TraversalHop) (*store.RelationPredicate, error) {
	return acl.UngatedTraversal(hop)
}

// traversalGateFromContext returns the traversal gate of the SAME read gate
// every other read decision in this request uses, so a traversal is never
// authorized by a different policy than the rows it filters.
//
// A request with no read gate on ctx gets the nop gate, as every other read
// does, so under no ACL the traversal runs ungated. The refusing gate covers
// only a read gate type that does not implement traversals: refusing beats
// inventing a policy beside the one in force.
func traversalGateFromContext(ctx context.Context) traversalGate {
	if g, ok := readGateFromContext(ctx).(traversalGate); ok {
		return g
	}
	return refusingTraversalGate{}
}

type refusingTraversalGate struct{}

func (refusingTraversalGate) GateTraversal(
	context.Context, string, acl.TraversalHop,
) (*store.RelationPredicate, error) {
	return nil, fmt.Errorf("%w: the request's read gate cannot authorize traversals", acl.ErrTraversalUnsupported)
}

// readGateCtxKey is the unexported type for context.WithValue. The
// stdlib contract requires non-bare-string context keys.
type readGateCtxKey struct{}

// withReadGate attaches g to ctx so handlers can pull it via
// readGateFromContext. Wired by attachACLRequest; tests that bypass
// the middleware (calling handlers directly) attach an explicit gate
// via this helper.
func withReadGate(ctx context.Context, g readGate) context.Context {
	return context.WithValue(ctx, readGateCtxKey{}, g)
}

// aclEnforcedCtxKey marks a request served under a Declarative policy.
type aclEnforcedCtxKey struct{}

// withACLEnforced marks ctx as served under a Declarative policy, so a read
// with no gate attached is denied rather than allowed. attachACLRequest sets
// it on every request, including the routes outside /api/ it attaches no
// gate to.
func withACLEnforced(ctx context.Context) context.Context {
	return context.WithValue(ctx, aclEnforcedCtxKey{}, true)
}

// readGateFromContext returns the gate attached via withReadGate. With none
// attached it returns denyReadGate when ctx was marked by withACLEnforced,
// and nopReadGate otherwise: allow-all is only for the wiring with no policy.
// Handlers MUST go through this helper (not direct ctx.Value lookups) so the
// nil-handling stays in one place (the fail-open shape RR-875A flagged on
// attachACLRequest).
func readGateFromContext(ctx context.Context) readGate {
	if ctx == nil {
		return nopReadGate{}
	}
	g, ok := ctx.Value(readGateCtxKey{}).(readGate)
	if ok && g != nil {
		return g
	}
	if enforced, _ := ctx.Value(aclEnforcedCtxKey{}).(bool); enforced {
		return denyReadGate{}
	}
	return nopReadGate{}
}

// attachBoundReadGate attaches the read gate of the Request already bound on
// ctx by acl.BindRequest. A route outside /api/ (the webhooks) binds its own
// identity, since attachACLRequest does not run for it, and calls this so its
// reads are gated by that identity rather than denied. Without a Declarative
// policy it returns ctx unchanged.
func attachBoundReadGate(ctx context.Context, a acl.ACL) (context.Context, error) {
	d, ok := a.(*acl.Declarative)
	if !ok || d == nil {
		return ctx, nil
	}
	req, err := d.RequestFrom(ctx)
	if err != nil {
		return ctx, err
	}
	gate, err := newACLReadGate(req)
	if err != nil {
		return ctx, err
	}
	return withReadGate(ctx, gate), nil
}

// denyReadGate refuses every read. It is the gate of a request served under a
// Declarative policy that reached a read without a gate attached: a wiring
// fault, which fails closed rather than open.
type denyReadGate struct{}

func (denyReadGate) PermitsRead(context.Context, string, string) (bool, error) { return false, nil }

func (denyReadGate) ReadableFacesMany(context.Context, string, []string) (acl.FaceVerdicts, error) {
	return acl.UniformVerdicts(acl.NoFacesVerdict()), nil
}

func (denyReadGate) ReadQuery(context.Context, string) acl.ReadQueryResult {
	return acl.ReadQueryResult{DenyAll: true}
}

func (denyReadGate) SearchScope(context.Context, []string) map[string]search.TypeScope {
	return map[string]search.TypeScope{}
}

func (denyReadGate) HoldsPermission(context.Context, string) bool { return false }

func (denyReadGate) HoldsPermissionOnAnyEntity(context.Context, string) bool { return false }

func (denyReadGate) PermitsWorld(context.Context, string) (bool, error) { return false, nil }
