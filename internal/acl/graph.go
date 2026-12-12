package acl

import (
	"context"
	"iter"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Graph is the narrow contract [Declarative] needs from the store.
// Declared at the consumer per AGENTS.md's "interfaces at the call
// site" rule; the wiring site (appbuild) supplies a store-backed
// implementation.
//
// The evaluator uses it only for per-subject probes:
//
//   - HasEdge reports whether a specific edge fromID --relType--> toID
//     exists. Used in per-entity local-role probes.
//   - OutgoingRelations returns the toIDs reachable from `fromID` via
//     edges of `relType`. Used for the inherit_roles_through ancestor
//     walk and for world grants conferred through a relation.
//
// The membership walk is not an evaluator probe. It runs once per
// operation in the [IdentityResolver], which sees this value only as a
// [MembershipReader].
//
// Both methods are read-only. Cross-request consistency is not
// guaranteed (and is not load-bearing — see the TKT-SVXL "Trust
// boundary" section).
//
// TKT-SVXL note: an earlier iteration of this interface returned a
// `[]string` slice with no error. The architect review flagged that
// silent error-drop in production was a security-regression mechanism
// (members disappearing = grants disappearing). The current signature
// adds an explicit error return; consumers propagate or abort.
//
// Production wiring uses aclstore.Graph (a store adapter). Tests
// that need a real graph use the same adapter over a memstore; tests
// that only exercise the legacy-Subject AuthorizeWrite path can use
// [NullGraph] — it answers "no edges" for every probe.
type Graph interface {
	// HasEdge reports whether the specific (from, relType, to) edge
	// exists. Returns false on backend error rather than propagating —
	// a missing edge and an error look the same to authz (deny by
	// absence). Operators see backend errors in the store's own logs.
	//
	// cond restricts the edge by its own properties ([store.PropPredicate],
	// matched as the store matches them); nil is unconstrained. A grant
	// probe passes the bound condition of a conditional role relation
	// (TKT-TKSCSBT); an implementation that ignored it would count an
	// expired grant.
	HasEdge(ctx context.Context, from, relType, to string, cond []store.PropPredicate) bool

	// OutgoingRelations returns the toIDs reachable from `fromID` via
	// `relType`, or an error if the backend lookup failed. Resolvers
	// abort the surrounding walk on error rather than under-counting —
	// under-counting members is safer than over-granting, but a
	// principal-resolution that proceeds with partial data is worse
	// than failing the request loud.
	//
	// cond restricts the edges as in [Graph.HasEdge].
	OutgoingRelations(ctx context.Context, from, relType string, cond []store.PropPredicate) ([]string, error)

	// HasOutgoingEdge reports whether any of fromIDs is the source of a
	// relType edge that matches cond, reading the zero tail as
	// [Graph.HasEdge] does. It is one store read that may stop at the first
	// match. Errors propagate: the caller decides how to fail.
	HasOutgoingEdge(ctx context.Context, relType string, cond []store.PropPredicate, fromIDs []string) (bool, error)
}

// PrincipalLookup resolves a raw principal string to entity ids by a
// natural-key property (`principal_property` on `user_entity_type`).
// Returned ids are in store order; the caller treats more than one match
// as an ambiguous key. The wiring site supplies aclstore.PrincipalLookup.
type PrincipalLookup interface {
	LookupEntityByProperty(ctx context.Context, entityType, property, value string) ([]string, error)
}

// NullGraph implements [Graph] with no edges. Intended for tests that
// construct a [*Declarative] but don't exercise group expansion,
// containment, or local-role probes — typically tests of the legacy
// AuthorizeWrite path that uses the EntityType/RelationType string
// shape instead of the [Subject] sum.
//
// Production wiring never uses NullGraph; it always supplies a real
// store-backed aclstore.Graph.
type NullGraph struct{}

// HasEdge always returns false.
func (NullGraph) HasEdge(context.Context, string, string, string, []store.PropPredicate) bool {
	return false
}

// OutgoingRelations always returns nil, nil.
func (NullGraph) OutgoingRelations(context.Context, string, string, []store.PropPredicate) ([]string, error) {
	return nil, nil
}

// HasOutgoingEdge always returns false, nil.
func (NullGraph) HasOutgoingEdge(context.Context, string, []store.PropPredicate, []string) (bool, error) {
	return false, nil
}

// NullGraphQueryer implements [store.GraphQueryer] with empty results.
// Intended for tests that construct a [*Declarative] but don't
// exercise [Request.ReadableFacesMany] or the list-side ReadQuery path.
// Returns (matched=0, total=0), an empty iterator, and no matching row for
// any id probe.
//
// Production wiring never uses NullGraphQueryer; it always passes the
// store itself (which implements GraphQueryer).
type NullGraphQueryer struct{}

// GraphQuery returns an empty iterator.
func (NullGraphQueryer) GraphQuery(context.Context, store.GraphQuery) iter.Seq2[*entity.Entity, error] {
	return func(_ func(*entity.Entity, error) bool) {}
}

// GraphCount returns (0, 0, nil).
func (NullGraphQueryer) GraphCount(context.Context, store.GraphQuery) (matched, total int, err error) {
	return 0, 0, nil
}

// MatchingFaces returns an empty map: no id matches.
func (NullGraphQueryer) MatchingFaces(context.Context, store.GraphQuery, []string) (map[string][]entity.Face, error) {
	return map[string][]entity.Face{}, nil
}

// MatchingFacesBatch returns an empty map per probe: no id matches.
func (n NullGraphQueryer) MatchingFacesBatch(
	ctx context.Context, probes []store.FaceProbe,
) ([]map[string][]entity.Face, error) {
	return store.MatchingFacesEach(ctx, n, probes)
}
