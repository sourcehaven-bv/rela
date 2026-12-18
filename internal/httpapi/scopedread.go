package httpapi

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// scopeRequest is what one collection read narrows by, beyond the ACL
// verdict itself.
//
// A struct rather than a parameter list because its purpose is to make the
// set of narrowings ENUMERABLE. Adding a dimension is then a field here plus
// one site in [scopedHeaders], instead of an edit to every handler that
// happens to read a collection — which is how the world and face narrowings
// each came to be threaded through some sites and not others.
type scopeRequest struct {
	// Type is the entity type to read. Required.
	Type string

	// Props are extra conjuncts ANDed onto the query: search prefilters,
	// pushed-down condition equalities. Applied to BOTH verdict branches.
	Props []store.PropPredicate

	// Faces limits the read to an allowlist of content states. Empty means
	// no face narrowing.
	Faces []entity.Face

	// ByIDs limits the read to the ids in IDs: a page scope's rows, or the
	// hits of a `?q=` search. The read then costs one MatchingFaces call
	// and one header read per matched face, whatever the size of the type.
	// ByIDs with no IDs reads nothing. A flag rather than "IDs non-nil",
	// because a nil slice that means "every row" next to an empty one that
	// means "no row" is a fail-open waiting to happen.
	//
	// The ids only narrow: each one still has to pass the verdict, the
	// world, the faces and the scope, exactly as on a full read.
	ByIDs bool
	IDs   []string

	// Scope is the resolved query scope, or nil for an unscoped read.
	// Applied as a Go-side filter AFTER the store read, because the
	// predicate language is richer than store.PropOp: a scope may use `~=`,
	// ordered comparison and disjunction, none of which lower.
	//
	// Store-safe conjuncts ARE pushed, separately, via ScopeProps — this
	// field is the authoritative re-check that makes the pushdown a
	// superset optimisation rather than the filter itself.
	//
	// A list page does not come here at all when its scope lowers exactly
	// (TKT-XKCNCL): listPageIn narrows its store query with
	// resolvedQueryScope.lower instead, and this Go pass is the fallback
	// for scopes that do not lower.
	//
	// Typed as an opaque handle rather than a *predicate.Program because
	// arch-lint keeps the condition engine above this package: the
	// composition root compiles the scope and supplies a matching
	// ScopeEval, exactly as it does for next-action matchers.
	Scope QueryScopeHandle

	// ScopeProps are the conjuncts of Scope the store can evaluate,
	// pre-lowered by the caller. A SUPERSET of the scope: passing them
	// narrows the rows the store returns, and Scope then removes the rest.
	// Passing none is always correct, only slower.
	ScopeProps []store.PropPredicate

	// Limit and Offset read one window of the type's rows in id order, the
	// order an unpaged read returns them in, so a caller that keeps only a
	// prefix reads only that prefix (TKT-CKLZMWB). Limit 0 with no ids is
	// refused: a read of every row goes through scanHeaders.
	//
	// A window is refused alongside Scope: Scope filters after the store
	// read, so a window of the store's rows is not a window of the result.
	Limit, Offset int

	// Budget counts the rows the store returned, before Scope removes any,
	// and fails the read with [errReadTooLarge] when they exceed it.
	//
	// Nil: accepted. The number of rows is not limited.
	Budget *rowBudget

	// ScopeFilter applies Scope to the rows the store returned. Supplied by
	// the caller because this package may not import predicatefns (arch-lint
	// keeps the condition engine above the data-entry app).
	//
	// Required when Scope is non-nil; a nil filter with a non-nil scope is
	// refused rather than silently skipping the filter, which would serve
	// the unscoped set.
	ScopeFilter QueryScopeFilter
}

// errReadTooLarge reports a read that would judge more rows in Go than its
// [rowBudget] allows.
var errReadTooLarge = errors.New("too many rows to select from")

// rowBudget is how many more rows a request may read to judge them in Go. The
// per-type reads of one request share it, one after the other. It counts only
// rows the read gate admits, so running out says nothing about hidden rows.
type rowBudget struct{ left, limit int }

func newRowBudget(limit int) *rowBudget { return &rowBudget{left: limit, limit: limit} }

// take spends n rows, or reports [errReadTooLarge] when fewer are left. A nil
// budget has no limit.
func (b *rowBudget) take(n int) error {
	if b == nil {
		return nil
	}
	if n > b.left {
		return fmt.Errorf("%w: rela reads at most %d rows for this request; narrow it", errReadTooLarge, b.limit)
	}
	b.left -= n
	return nil
}

// QueryScopeHandle is a compiled query scope, opaque to this package.
//
// The concrete type is *predicate.Program, which this package may not name
// (arch-lint: the condition/policy engine sits above the data-entry app). The
// handle travels from the composition root, which compiled it, to
// [QueryScopeFilter], which the same root supplied — so the two always
// agree about the dynamic type and nothing here has to.
type QueryScopeHandle any

// QueryScopeFilter applies a scope to a batch of rows and returns the ones
// that satisfy it.
//
// A batch rather than a per-row call because a scope may contain
// `related(...)`, which is answered by one store query over all candidates —
// per row it would be the N+1 the collection-read rules forbid. gate
// authorizes each traversal for the request's principal; match answers it
// against the store. Both are passed per call and never retained, so no
// answer outlives the request that computed it.
//
// Errors are propagated, never folded into "no match": an identity scope
// evaluated with no principal must fail the request rather than render an
// empty page that reads as "you have nothing".
type QueryScopeFilter func(
	ctx context.Context, scope QueryScopeHandle, entityType string, headers []store.EntityHeader,
	gate func(context.Context, string, acl.TraversalHop) (*store.RelationPredicate, error),
	match func(context.Context, store.GraphQuery, []string) (map[string]bool, error),
) ([]store.EntityHeader, error)

// QueryScopeLower rewrites a scope as store predicates, so a list the store
// can page by itself stays paged when a scope applies (TKT-XKCNCL).
//
// ok=false means the scope does not lower exactly, or a traversal cannot be
// gated for this principal: take the [QueryScopeFilter] path, which gives the
// same rows or the same error. empty=true means a positive traversal is
// denied and none is refused, so no row matches; a denied negated traversal
// narrows nothing and drops out. Otherwise frag's Props, Related and Where are
// ANDed onto the read query. gate is the request's traversal gate, the one
// [QueryScopeFilter] receives.
type QueryScopeLower func(
	ctx context.Context, scope QueryScopeHandle, entityType string,
	gate func(context.Context, string, acl.TraversalHop) (*store.RelationPredicate, error),
) (frag store.GraphQuery, empty, ok bool)

// scopedHeaders is the bounded data-entry collection read. With [scanHeaders]
// it takes its query from [scopedQuery], which holds the one verdict switch,
// so a new narrowing applies to both branches or neither.
// A zero verdict is refused rather than aliased to AllowAll, and the ACL's
// cached query is copied before stamping. Reads are bounded by ids or by a
// window (Limit > 0); others are refused. withheld=true means the read was
// refused, which callers use to skip work such as `?q=` (RR-X56H) while the
// wire stays identical. [planListPushdown] builds the same query in paged
// shape; change both together. Returns content-free headers.
func scopedHeaders(
	ctx context.Context, svc Services, rqr acl.ReadQueryResult, req scopeRequest,
) (headers []store.EntityHeader, withheld bool, err error) {
	switch {
	case req.Limit < 0 || req.Offset < 0:
		return nil, false, fmt.Errorf("%w: a negative read window on %q", errListLoad, req.Type)
	case (req.Limit > 0 || req.Offset > 0) && (req.Scope != nil || req.ByIDs):
		return nil, false, fmt.Errorf("%w: a read window with a query scope or ids on %q", errListLoad, req.Type)
	case !req.ByIDs && req.Limit == 0:
		return nil, false, fmt.Errorf("%w: an unbounded read of %q; use scanHeaders", errListLoad, req.Type)
	}

	q, errClass, withheld, err := scopedQuery(ctx, rqr, req)
	if withheld || err != nil {
		return nil, withheld, err
	}

	var out []store.EntityHeader
	if req.ByIDs {
		out, err = headersByIDs(ctx, svc, q, req.IDs, req.Budget, errClass)
	} else {
		q.Limit, q.Offset = req.Limit, req.Offset
		out, err = collectHeaders(ctx, svc, q, errClass)
	}
	if err == nil && !req.ByIDs {
		err = req.Budget.take(len(out))
	}
	if err != nil {
		return nil, false, err
	}
	out, err = applyScope(ctx, svc, out, req)
	return out, false, err
}

// scanHeaders reads every row q admits, then applies req's query scope in Go.
// q, errClass and req must come from one [scopedQuery] call, as pinned by
// TestScanHeaders_TakesItsQueryFromScopedQuery. The read is unpaged and
// charged to the caller by the unpaged-read guard; new code should page
// through [scopedHeaders]. A query with no type is refused, since it is the
// zero query a withheld verdict returns.
func scanHeaders(
	ctx context.Context, svc Services, q store.GraphQuery, errClass error, req scopeRequest,
) ([]store.EntityHeader, error) {
	if q.EntityType == "" || q.EntityType != req.Type {
		return nil, fmt.Errorf("%w: a scan of %q with a query for %q", errListLoad, req.Type, q.EntityType)
	}
	if req.Budget != nil {
		return nil, fmt.Errorf("%w: a scan of %q with a row budget; use budgetedHeaders", errListLoad, req.Type)
	}
	out, err := collectHeaders(ctx, svc, q, errClass)
	if err != nil {
		return nil, err
	}
	return applyScope(ctx, svc, out, req)
}

// budgetedHeaders is [scanHeaders] for a req with a Budget: it reads one row
// more than the budget allows at most, and applies req's scope only when the
// rows fit.
func budgetedHeaders(
	ctx context.Context, svc Services, rqr acl.ReadQueryResult, req scopeRequest,
) ([]store.EntityHeader, error) {
	window := req
	window.Scope, window.ScopeFilter = nil, nil
	window.Limit = req.Budget.left + 1
	out, _, err := scopedHeaders(ctx, svc, rqr, window)
	if err != nil {
		return nil, err
	}
	return applyScope(ctx, svc, out, req)
}

// scopedQuery is the verdict half of [scopedHeaders] and [scanHeaders]: the
// store query one collection read of req.Type runs for this principal, with
// every query-level narrowing stamped on. errClass is errListLoad for an
// allow-all read and errACLListQuery otherwise; withheld is as for
// scopedHeaders. req.Scope is not in the query, so a caller that pages or
// counts it directly must not pass a Scope. Props is always a fresh slice.
func scopedQuery(
	ctx context.Context, rqr acl.ReadQueryResult, req scopeRequest,
) (q store.GraphQuery, errClass error, withheld bool, err error) {
	if readWithheld(ctx, rqr) {
		return q, nil, true, nil
	}

	switch {
	case rqr.AllowAll:
		q = store.GraphQuery{EntityType: req.Type, Props: append([]store.PropPredicate(nil), allProps(req)...)}
		errClass = errListLoad

	case rqr.Query == nil:
		return q, nil, false,
			fmt.Errorf("%w: zero ReadQueryResult for type %q", errACLListQuery, req.Type)

	default:
		q = *rqr.Query
		q.Props = append(append([]store.PropPredicate(nil), q.Props...), allProps(req)...)
		errClass = errACLListQuery
	}
	return stampScope(ctx, q, req), errClass, false, nil
}

// headersByIDs answers q for the candidate ids only: one MatchingFaces call
// decides which rows q admits, and one header read per matched face loads
// them. Its cost follows len(ids). q is fully stamped, so verdict, world,
// faces and props apply as on a scan. budget is spent on the rows q admits,
// before they are loaded. Rows are sorted by id, then face. A
// write between the two statements can serve a newer header.
func headersByIDs(
	ctx context.Context, svc Services, q store.GraphQuery, ids []string, budget *rowBudget, errClass error,
) ([]store.EntityHeader, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	faces, err := svc.Store.MatchingFaces(ctx, q, ids)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errClass, err)
	}
	byFace := make(map[entity.Face][]string)
	rows := 0
	for id, fs := range faces {
		rows += len(fs)
		for _, f := range fs {
			byFace[f] = append(byFace[f], id)
		}
	}
	if err := budget.take(rows); err != nil {
		return nil, err
	}
	var out []store.EntityHeader
	for _, face := range slices.Sorted(maps.Keys(byFace)) {
		eq := store.EntityQuery{Type: q.EntityType, IDs: byFace[face], Faces: store.AtFaces(face)}
		for h, err := range store.ListEntityHeaders(ctx, svc.Store, eq) {
			if err != nil {
				return nil, fmt.Errorf("%w: %w", errListLoad, err)
			}
			out = append(out, h)
		}
	}
	slices.SortFunc(out, func(a, b store.EntityHeader) int {
		if c := strings.Compare(a.ID, b.ID); c != 0 {
			return c
		}
		return strings.Compare(string(a.Face), string(b.Face))
	})
	return out, nil
}

// readWithheld reports whether [scopedHeaders] refuses the read outright: a
// denied world or a DenyAll verdict. A caller that must do work BEFORE the
// read, such as the `?q=` search whose hits narrow it, asks this first, so a
// principal who may read nothing never reaches that work (RR-X56H).
func readWithheld(ctx context.Context, rqr acl.ReadQueryResult) bool {
	return worldFromContext(ctx).blocksAllReads() || rqr.DenyAll
}

// narrowToReach narrows a page scope's ids to reach, or returns reach when
// no page scope applies.
func narrowToReach(pageIDs map[string]bool, pageScoped bool, reach map[string]bool) map[string]bool {
	if !pageScoped {
		return reach
	}
	out := make(map[string]bool, min(len(pageIDs), len(reach)))
	for id, ok := range pageIDs {
		if ok && reach[id] {
			out[id] = true
		}
	}
	return out
}

// narrowingIDs is the id set a list read is narrowed to: the page scope's
// rows, the `?q=` hits, or the rows in both when both apply. narrowed is
// false when neither applies, and the read is then not narrowed at all.
// Sorted, so the store sees the same query for the same request.
func narrowingIDs(
	pageScoped bool, pageIDs map[string]bool, hits freeTextIDsForTypeResult,
) (ids []string, narrowed bool) {
	switch {
	case pageScoped && hits.HasFilter:
		for id := range hits.IDs {
			if pageIDs[id] {
				ids = append(ids, id)
			}
		}
	case pageScoped:
		for id, ok := range pageIDs {
			if ok {
				ids = append(ids, id)
			}
		}
	case hits.HasFilter:
		for id := range hits.IDs {
			ids = append(ids, id)
		}
	default:
		return nil, false
	}
	slices.Sort(ids)
	return ids, true
}

// allProps is the full conjunct set pushed to the store: the caller's own
// predicates plus the scope's pushable ones. Both narrow, both are ANDed, and
// both must ride on EVERY verdict branch — see the RR-GQWRLD note above.
func allProps(req scopeRequest) []store.PropPredicate {
	if len(req.ScopeProps) == 0 {
		return req.Props
	}
	out := make([]store.PropPredicate, 0, len(req.Props)+len(req.ScopeProps))
	out = append(out, req.Props...)
	return append(out, req.ScopeProps...)
}

// applyScope runs the query scope's predicate over rows the store returned.
// It is the authoritative filter: ScopeProps narrows only what the store can
// evaluate. A nil filter with a non-nil scope is an error, not a skip. A
// `related(...)` in the scope uses the request's read gate, world and faces.
func applyScope(
	ctx context.Context, svc Services, headers []store.EntityHeader, req scopeRequest,
) ([]store.EntityHeader, error) {
	if req.Scope == nil || len(headers) == 0 {
		return headers, nil
	}
	if req.ScopeFilter == nil {
		return nil, fmt.Errorf("%w: query scope on %q has no evaluator", errListLoad, req.Type)
	}
	match := func(ctx context.Context, q store.GraphQuery, ids []string) (map[string]bool, error) {
		return store.MatchingIDs(ctx, svc.Store, stampScope(ctx, q, req), ids)
	}
	out, err := req.ScopeFilter(ctx, req.Scope, req.Type, headers,
		traversalGateFromContext(ctx).GateTraversal, match)
	if err != nil {
		return nil, fmt.Errorf("%w: query scope on %q: %w", errListLoad, req.Type, err)
	}
	return out, nil
}

// stampScope applies every ctx- and request-derived narrowing to q.
//
// It stamps the ctx-derived dimensions, the world and the face allowlist.
// The other narrowings are applied in [scopedHeaders] itself: the props
// through allProps on both verdict branches, the ids through the ByIDs
// read, and the query scope through applyScope.
func stampScope(ctx context.Context, q store.GraphQuery, req scopeRequest) store.GraphQuery {
	q.Faces = store.InWorld(worldScopeFrom(ctx))
	if len(req.Faces) > 0 {
		q.FaceIn = req.Faces
	}
	return q
}

// collectHeaders drains a GraphQueryHeaders iterator, failing loud on the
// first error rather than returning a partial slice — a truncated collection
// read is indistinguishable from a genuinely small one.
func collectHeaders(
	ctx context.Context, svc Services, q store.GraphQuery, errClass error,
) ([]store.EntityHeader, error) {
	var out []store.EntityHeader
	for h, err := range store.GraphQueryHeaders(ctx, svc.Store, q) {
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errClass, err)
		}
		out = append(out, h)
	}
	return out, nil
}

// scopedEntities is [scopedHeaders] adapted to the header-entity shape most
// callers want. Separate rather than a flag because the header form is the
// one new code should reach for.
//
// It drops the withheld flag: a withheld read returns no rows, and none of
// its callers skips work on it.
func scopedEntities(
	ctx context.Context, svc Services, rqr acl.ReadQueryResult, req scopeRequest,
) ([]*entity.Entity, error) {
	headers, _, err := scopedHeaders(ctx, svc, rqr, req)
	if err != nil {
		return nil, err
	}
	return headerEntities(headers), nil
}

// headerEntities converts content-free headers to header entities.
func headerEntities(headers []store.EntityHeader) []*entity.Entity {
	out := make([]*entity.Entity, 0, len(headers))
	for _, h := range headers {
		out = append(out, headerEntity(h))
	}
	return out
}
