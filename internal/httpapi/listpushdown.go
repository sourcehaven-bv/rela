package httpapi

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/queryplan"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// List paging pushdown (TKT-1U8XYN).
//
// The list pipeline's general shape — load the whole type, filter, sort and
// slice in Go — exists because some of its inputs cannot be expressed to
// the store: free-text search, relation filters by title, typed comparisons. Most
// requests carry none of those: the SPA's default list is "this type,
// maybe an equality filter, sorted by one property, page N". For that shape
// the store can do the filtering, ordering and paging itself, so a page
// costs one bounded read plus one count instead of a scan of the type.
//
// The pushed and the Go path must return the same rows in the same order,
// and that is a matter of eligibility, not of translation cleverness: the
// plan only pushes what both sides evaluate identically. Equality and
// inequality on scalar STRING-shaped properties (string, enum, date,
// datetime, custom types) compare byte-for-byte on both sides. A range on a
// default-format date with a calendar-day bound agrees too: both read the
// stored day with store.CalendarDay, and YYYY-MM-DD text sorts as the days
// do; ordering by
// such a property is byte-wise on both sides with absent values last (see
// applyV1Sorting). A relation filter by target id is pushed as a gated
// traversal ([lowerRelationFilters], TKT-ZKPA1E). Anything else — integers
// (byte order is not numeric order), lists, `contains`/`in`, other range
// filters, free text, relation filters by title — stays on the Go path.
// Pinned by the differential test in listpushdown_test.go.
//
// The ACL is honored by construction: the pushed query IS the principal's
// compiled read query (or an unconstrained one for an allow-all principal)
// with the request's world and face set stamped on a copy, and the total is
// the scoped count — never the type's row count (RR-SSPCCI, RR-J1VAW0).
//
// A query scope or a list `condition:` is pushed only when it lowers EXACTLY
// (queryplan.LowerCondition): its comparisons join the props and each
// `related(...)` becomes a [store.GraphQuery.Related] entry gated for the
// principal. One that does not lower keeps the whole request on the Go path
// (TKT-XKCNCL, TKT-I39Y7N4).

// listPlan is a list request the store can page by itself. errClass is
// the failure the Go path would have reported for the same principal —
// errListLoad for an allow-all read, errACLListQuery for a compiled one —
// so a backend fault surfaces identically on either path.
type listPlan struct {
	query    store.GraphQuery
	errClass error
}

// modifiedSortKey is the virtual sort key that orders by modification time.
const modifiedSortKey = "modified"

// idSortKey sorts by id.
const idSortKey = "id"

// planListPushdown decides whether the request is eligible and, if so, builds
// the paged query. ok=false means "take the Go path" and is never an error.
// The query is a [gatedListQuery], so the store never filters or orders by a
// property hidden from the principal on some row. A sort on `modified`
// declines when the type declares a property of that name, since the Go path
// orders by modification time.
func planListPushdown(
	meta *metamodel.Metamodel, typeName string, gated gatedListQuery,
	rqr acl.ReadQueryResult, world store.WorldScope, page, perPage int,
) (listPlan, bool) {
	query, isRelationKey := gated.params, gated.isRelationKey
	if queryGet(query, "q") != "" || rqr.DenyAll {
		return listPlan{}, false
	}
	def, ok := meta.GetEntityDef(typeName)
	if !ok {
		return listPlan{}, false
	}
	stringShaped := func(property string) bool {
		pd, ok := def.Properties[property]
		return ok && queryplan.StringShaped(meta, pd)
	}

	var props []store.PropPredicate
	for key, values := range query {
		if !strings.HasPrefix(key, "filter[") || len(values) == 0 {
			continue
		}
		fk, err := parseFilterKey(key)
		if err != nil || fk.arrayForm {
			return listPlan{}, false
		}
		if isRelationKey != nil && isRelationKey(fk.property) {
			if !pushableRelationFilter(meta, gated, key, fk, values) {
				return listPlan{}, false
			}
			continue
		}
		property, operator := fk.property, fk.operator
		if !stringShaped(property) || len(values) != 1 {
			return listPlan{}, false
		}
		value := resolveFilterVariable(values[0], gated.user, gated.now)
		switch operator {
		case "eq":
			props = append(props, store.PropPredicate{
				Property: property, Op: store.PropEqual, Value: value, Scalar: value != "",
			})
		case "ne":
			if strings.Contains(value, ",") {
				return listPlan{}, false
			}
			props = append(props, store.PropPredicate{Property: property, Op: store.PropNotEqual, Value: value})
		case "gt", "gte", "lt", "lte":
			pred, ok := dateRangePredicate(def.Properties[property], property, operator, value)
			if !ok {
				return listPlan{}, false
			}
			props = append(props, pred)
		default:
			return listPlan{}, false
		}
	}

	order, ordered := pushdownOrder(meta, def, parseSortParam(query), stringShaped)
	if !ordered {
		return listPlan{}, false
	}

	var gq store.GraphQuery
	errClass := errACLListQuery
	switch {
	case rqr.AllowAll:
		gq = store.GraphQuery{EntityType: typeName}
		errClass = errListLoad
	case rqr.Query != nil:
		// why: the ACL layer reuses its query per principal, so this must be a copy.
		gq = *rqr.Query
	default:
		return listPlan{}, false
	}
	gq.Faces = store.InWorld(world)
	gq.FaceIn = rqr.Faces
	gq.Props = append(append([]store.PropPredicate(nil), gq.Props...), props...)
	gq.OrderBy = order
	gq.Limit = perPage
	gq.Offset = (page - 1) * perPage
	return listPlan{query: gq, errClass: errClass}, true
}

// dateRangePredicate pushes an ordered filter on a date in the default
// format with a calendar-day bound (TKT-E647BLK). The Go path reads the
// stored date through [store.CalendarDay] (orderedFilterText) and compares
// UTC midnights, which is [store.OrderDate]'s byte order. Any other type or
// bound declines.
func dateRangePredicate(pd metamodel.PropertyDef, property, operator, value string) (store.PropPredicate, bool) {
	if !queryplan.IsISODate(pd) || !store.IsCalendarDate(value) {
		return store.PropPredicate{}, false
	}
	var op store.PropOp
	switch operator {
	case "gt":
		op = store.PropGreater
	case "gte":
		op = store.PropGreaterEqual
	case "lt":
		op = store.PropLess
	case "lte":
		op = store.PropLessEqual
	default:
		return store.PropPredicate{}, false
	}
	return store.PropPredicate{Property: property, Op: op, Value: value, Kind: store.OrderDate}, true
}

// pushdownOrder is the store order for specs, or false when a key cannot be
// ordered in the store: modified, or a property that is not string-shaped.
// A trailing ascending id is dropped, since the store breaks ties on it.
func pushdownOrder(
	meta *metamodel.Metamodel, def *metamodel.EntityDef, specs []filter.SortSpec, stringShaped func(string) bool,
) ([]store.OrderSpec, bool) {
	if n := len(specs); n > 0 && specs[n-1].Property == idSortKey && !specs[n-1].IsDescending() {
		specs = specs[:n-1]
	}
	order := make([]store.OrderSpec, 0, len(specs))
	for _, spec := range specs {
		if spec.Property == modifiedSortKey || !stringShaped(spec.Property) {
			return nil, false
		}
		order = append(order, store.OrderSpec{
			Property:   spec.Property,
			Descending: spec.IsDescending(),
			Values:     queryplan.DeclaredValues(meta, def, spec.Property),
		})
	}
	return order, true
}

// listNarrowing is what decides a list request's MEMBERSHIP beyond its
// filter[...] params: the view's `condition:` and its query scope. It is
// resolved once and shared by the two consumers that must agree on it — the
// page (listPipeline.listPageIn) and the position inside that page
// (handleV1EntityPosition) — because both narrowings are invisible to
// planListPushdown. A caller that planned a pushdown without consulting them
// would answer for the UNFILTERED superset (BUG-F1LTP1's failure shape), which
// is why the gate lives in one function rather than at each call site.
type listNarrowing struct {
	cond  ViewConditionMatcher
	scope resolvedQueryScope
	// state is the schema the operation loaded once; pushdownPlan reads the
	// metamodel from it rather than loading the schema again.
	state *Schema
	// fields decides whether the condition may be pushed: the Go path
	// judges it on the redacted row. Nil: accepted, and the condition then
	// stays on the Go path.
	fields fieldVisibility
}

// resolveListNarrowing resolves both narrowings and stamps the query identity
// on ctx when either is present: both may name `current_user`, the scope
// binds before the store read and the condition runs in Go afterwards
// against this ctx. The bind is idempotent. fn compiles the view conditions.
func resolveListNarrowing(
	ctx context.Context, a *App, fn ViewConditionFunc, state *Schema, typeName string, query map[string][]string,
) (context.Context, listNarrowing, error) {
	n := listNarrowing{
		state:  state,
		fields: a.fieldResolver,
	}
	var err error
	if n.cond, err = requestViewCondition(fn, state, typeName, query); err != nil {
		return ctx, n, err
	}
	scopeName, err := queryScopeParam(query)
	if err != nil {
		return ctx, n, err
	}
	if n.scope, err = viewQueryScope(a.queryScopes, state.Cfg, state.Meta, typeName, scopeName); err != nil {
		return ctx, n, err
	}
	if n.cond != nil || n.scope.Scope != nil {
		if ctx, err = bindQueryIdentity(ctx, n.scope); err != nil {
			return ctx, n, err
		}
	}
	return ctx, n, nil
}

// pushdownPlan is the ONE eligibility decision for serving a list request
// from the store. ok is false when the caller keeps the Go path; empty
// reports a narrowing whose traversal the gate denied, so no row matches.
// Every narrowing must be one the store applies exactly
// (queryplan.LowerCondition), or a store-side page would have wrong counts and
// boundaries. A page scope, a reach, or a roll-up filter or sort declines.
// Declining is always correct, only slower. The scope is lowered before the
// condition, as the Go path applies it first.
func (n listNarrowing) pushdownPlan(
	ctx context.Context, typeName string, query gatedListQuery, page, perPage int,
) (plan listPlan, empty, ok bool) {
	if hasPageScope(query.params) || query.reach != nil || worldFromContext(ctx).blocksAllReads() ||
		queriedRollups(n.state.Meta, typeName, query) != nil {

		return listPlan{}, false, false
	}
	rqr := readGateFromContext(ctx).ReadQuery(ctx, typeName)
	plan, ok = planListPushdown(n.state.Meta, typeName, query, rqr, worldScopeFrom(ctx), page, perPage)
	if !ok {
		return listPlan{}, false, false
	}
	if n.scope.Scope != nil {
		frag, denied, lowered := n.scope.lower(ctx, typeName)
		switch {
		case !lowered:
			return listPlan{}, false, false
		case denied:
			return listPlan{}, true, true
		}
		if plan, lowered = plan.narrowed(frag); !lowered {
			return listPlan{}, false, false
		}
	}
	frag, denied, lowered := lowerRelationFilters(ctx, n.state, typeName, query)
	switch {
	case !lowered:
		return listPlan{}, false, false
	case denied:
		return listPlan{}, true, true
	}
	if plan, lowered = plan.narrowed(frag); !lowered {
		return listPlan{}, false, false
	}
	if n.cond != nil {
		frag, denied, lowered := lowerViewCondition(ctx, n.cond, n.fields, typeName)
		switch {
		case !lowered:
			return listPlan{}, false, false
		case denied:
			return listPlan{}, true, true
		}
		if plan, lowered = plan.narrowed(frag); !lowered {
			return listPlan{}, false, false
		}
	}
	return plan, false, true
}

// pushableRelationFilter reports whether the relation filter at key may be
// answered in the store: one `eq` or `ne` value that names a served target
// by id, over an identity-scoped relation. A content-scoped edge belongs to
// one face of its source, which the Go path checks per edge (BUG-ISJHML)
// and a traversal does not.
func pushableRelationFilter(
	meta *metamodel.Metamodel, gated gatedListQuery, key string, fk filterKey, values []string,
) bool {
	target, ok := gated.relationTargets[key]
	return ok && target.id != "" && len(values) == 1 &&
		(fk.operator == "eq" || fk.operator == "ne") &&
		!metamodel.IsContentScoped(meta, fk.property)
}

// lowerRelationFilters rewrites each id relation filter of q, in key order,
// as a traversal gated for the principal, as [lowerViewCondition] does for
// `related(...)`: `ne` negates it, a denied `eq` empties the page and a
// denied `ne` adds nothing. A filter [pushableRelationFilter] refuses, or
// any other refusal, keeps the Go path. So does a target type with
// faces unless the principal reads it whole: no test yet compares the two
// paths for that case.
func lowerRelationFilters(
	ctx context.Context, state *Schema, typeName string, q gatedListQuery,
) (frag store.GraphQuery, empty, ok bool) {
	gate := traversalGateFromContext(ctx)
	for _, key := range slices.Sorted(maps.Keys(q.relationTargets)) {
		target := q.relationTargets[key]
		fk, err := parseFilterKey(key)
		if err != nil || fk.arrayForm || !pushableRelationFilter(state.Meta, q, key, fk, q.params[key]) {
			return store.GraphQuery{}, false, false
		}
		if metamodel.HasFaces(state.Meta, target.entityType) {
			if rq := readGateFromContext(ctx).ReadQuery(ctx, target.entityType); !rq.AllowAll || rq.Faces != nil {
				return store.GraphQuery{}, false, false
			}
		}
		direction, _ := state.Cfg.RelationFilterDirection(typeName, fk.property)
		hop := acl.TraversalHop{
			RelationTypes: []string{fk.property}, Incoming: direction.IsIncoming(),
			EntityType: target.entityType, EndpointIDs: []string{target.id},
		}
		negate := fk.operator == "ne"
		pred, err := gate.GateTraversal(ctx, typeName, hop)
		switch {
		case errors.Is(err, acl.ErrTraversalDenied):
			empty = empty || !negate
			continue
		case err != nil, pred == nil, pred.Negate:
			return store.GraphQuery{}, false, false
		}
		rel := store.DirectedRelation{Incoming: hop.Incoming, Pred: *pred}
		rel.Pred.Negate = negate
		frag.Related = append(frag.Related, rel)
	}
	return frag, empty, true
}

// viewConditionLowerer is the optional capability a [ViewConditionMatcher]
// offers to be answered in the store (TKT-I39Y7N4). Optional so a matcher
// without it keeps every condition on the Go path, which is always correct.
type viewConditionLowerer interface {
	// EntityType is the type the condition was compiled against.
	EntityType() string
	// EntityAttributes are the entity fields the condition reads.
	EntityAttributes() []string
	// Lower rewrites the condition for the principal gate authorizes; see
	// [QueryScopeLower] for the outcomes.
	Lower(
		ctx context.Context, gate func(context.Context, string, acl.TraversalHop) (*store.RelationPredicate, error),
	) (frag store.GraphQuery, empty, ok bool)
}

// lowerViewCondition rewrites a view condition as a store query fragment for
// rows of typeName, or reports ok=false to keep the Go path. The Go path
// judges the REDACTED row, so every attribute the condition reads must be
// visible on every row; otherwise a hidden field could decide which rows
// match; a roll-up read is no exception. A roll-up comparison lowers only
// through a matcher that binds it ([rollupConditionMatcher.Lower]); any
// other keeps the Go path. Each `related(...)` is gated with the
// request's traversal gate. A lowering that admits another whole-record call
// besides related(...) must extend this check.
func lowerViewCondition(
	ctx context.Context, m ViewConditionMatcher, fields fieldVisibility, typeName string,
) (frag store.GraphQuery, empty, ok bool) {
	l, isLowerer := m.(viewConditionLowerer)
	if !isLowerer || fields == nil || l.EntityType() != typeName {
		return store.GraphQuery{}, false, false
	}
	for _, attr := range l.EntityAttributes() {
		if !fields.FieldVisibleOnEveryRow(ctx, typeName, attr) {
			return store.GraphQuery{}, false, false
		}
	}
	return l.Lower(ctx, traversalGateFromContext(ctx).GateTraversal)
}

// position answers where id sits in the plan's ordered, ACL-scoped result
// (TKT-U9DYW4): the same query the page read runs, asked a different
// question, so a page and the position inside it cannot disagree.
func (p listPlan) position(ctx context.Context, st store.Store, id string) (store.Position, bool, error) {
	pos, found, err := store.GraphPosition(ctx, st, p.query, id)
	if err != nil {
		return store.Position{}, false, fmt.Errorf("%w: %w", p.errClass, err)
	}
	return pos, found, nil
}

// narrowed ANDs a lowered query scope onto the plan (TKT-XKCNCL), its Where
// tree included (TKT-8HY05WB). Nothing is shared: the base query may share
// its backing arrays with the ACL layer's per-principal ReadQueryResult, and
// a plan is narrowed more than once.
//
// ok=false means the combined Where is over the store's limits
// ([store.ValidateCond]) though each part is within them: take the Go path,
// which answers the same rows.
func (p listPlan) narrowed(frag store.GraphQuery) (listPlan, bool) {
	where := store.AndWhere(p.query.Where, frag.Where)
	if where != nil && store.ValidateCond(*where) != nil {
		return listPlan{}, false
	}
	p.query.Props = append(append([]store.PropPredicate(nil), p.query.Props...), frag.Props...)
	p.query.Related = append(append([]store.DirectedRelation(nil), p.query.Related...), frag.Related...)
	p.query.Where = where
	return p, true
}

// run executes the plan: the scoped total in one count and the page in one
// content-free read. Rows come back as content-free entities
// (rowcontent.go), exactly what the Go path hands the handler.
func (p listPlan) run(ctx context.Context, st store.Store) (rows []*entityPkg.Entity, total int, err error) {
	total, err = scopedTotal(ctx, st, p.query)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", p.errClass, err)
	}
	rows = make([]*entityPkg.Entity, 0, p.query.Limit)
	for h, herr := range store.GraphQueryHeaders(ctx, st, p.query) {
		if herr != nil {
			return nil, 0, fmt.Errorf("%w: %w", p.errClass, herr)
		}
		rows = append(rows, headerEntity(h))
	}
	return rows, total, nil
}

// scopedTotal returns the number of rows the (ACL-scoped) query matches. It
// deliberately exposes only the matched count: GraphCount also reports the
// type's total, which for a gated principal is a count over rows they may
// not see (RR-SSPCCI), a handler holding both integers can ship the wrong
// one, and computing it is the costlier of the two statements.
func scopedTotal(ctx context.Context, st store.Store, q store.GraphQuery) (int, error) {
	return store.CountMatched(ctx, st, q)
}
