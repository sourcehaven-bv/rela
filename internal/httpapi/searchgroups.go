package httpapi

import (
	"context"
	"errors"
	"fmt"
	"slices"

	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/queryplan"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// errSearchGroupTooLarge marks a grouped search count whose Go path would
// fold more than maxSearchGroupRows hits; HTTP 422.
var errSearchGroupTooLarge = errors.New("too many hits to count by group")

// maxSearchGroupRows is the most hits the Go path of a grouped search count
// folds. A variable so a test can lower it.
var maxSearchGroupRows = 20000

// searchGroups counts every hit the principal reads of a search per value
// of property (`/_search?q=...&group_by=p`), as a dashboard breakdown draws
// them. A planned structured query over a property [searchGroupsPushed]
// accepts is counted in the store. Others count redacted hits in Go: free
// text within its relevance cap, the rest refused over maxSearchGroupRows
// (at most that many plus one are read, whatever its sort or types). A hidden
// value counts in no group and sets partial. Nothing is cached; an
// undeclared property is errBadGroup. shared is [queryOptions.shared].
func (h *entityReadHandler) searchGroups(
	ctx context.Context, gated gatedSearchQuery, exactType, property string, shared *sharedHits,
) (groups []v1.ListGroup, partial bool, err error) {
	query := gated.text
	svc := h.services()
	if !declaredAnywhere(svc.Meta, property) {
		return nil, false, fmt.Errorf("%w: %q is not a property of any type", errBadGroup, property)
	}
	if plan, scope, ok := structuredPlan(ctx, svc, query, exactType); ok {
		if len(scope) == 0 {
			return []v1.ListGroup{}, false, nil
		}
		counted, pushed, perr := h.searchGroupsPushed(ctx, svc, plan, scope, property)
		if perr != nil || pushed {
			return counted, false, perr
		}
	}
	freeText := parseSearchQuery(ctx, query).HasFreeText()
	opts := queryOptions{exactType: exactType, shared: shared}
	if !freeText {
		opts.firstN, opts.unordered = maxSearchGroupRows+1, true
	}
	rows, _, err := h.queries().executeQueryCut(ctx, query, opts)
	if err != nil {
		return nil, false, err
	}
	if exactType != "" {
		rows = slices.DeleteFunc(rows, func(e *entityPkg.Entity) bool { return e.Type != exactType })
	}
	if !freeText && len(rows) > maxSearchGroupRows {
		return nil, false, fmt.Errorf("%w: %d hits, at most %d; narrow the query",
			errSearchGroupTooLarge, len(rows), maxSearchGroupRows)
	}
	axis := searchAxis(h.schema().Meta, rows, property)
	red := affRedactor{aff: h.affordances}
	ctx = visibility.PrimeTraversals(ctx, red, rows)
	redacted := make([]*entityPkg.Entity, len(rows))
	for i, e := range rows {
		redacted[i] = visibility.Redact(ctx, red, e)
	}
	counts, partial := groupCounts(redacted, axis, nil)
	groups = make([]v1.ListGroup, 0, len(counts))
	for _, c := range counts {
		groups = append(groups, searchGroup(property, c.Value, c.Count))
	}
	return groups, partial, nil
}

// searchGroupsPushed counts plan's hits per value of property in the store.
// pushed is false when the store cannot count them exactly: a property that
// is not a stored string-shaped one on every type, or one hidden from the
// principal on some row by the rule this read redacts by (visibleForRead),
// which the Go path folds out after redaction. A
// type with more than store.MaxGroupCount values also takes the Go path.
func (h *entityReadHandler) searchGroupsPushed(
	ctx context.Context, svc Services, plan searchPlan, scope map[string]search.TypeScope, property string,
) (groups []v1.ListGroup, pushed bool, err error) {
	values, ok := h.pushableGroupKey(ctx, svc.Meta, plan.types, property)
	if !ok {
		return nil, false, nil
	}
	queries, err := plan.searchQueries(ctx, scope)
	if err != nil {
		return nil, true, err
	}
	spec := store.GroupSpec{
		By: []store.OrderSpec{{Property: property, Values: values}}, MaxGroups: store.MaxGroupCount,
	}
	counts := map[string]int{}
	for _, tq := range queries {
		q := tq.query
		q.Limit, q.Offset, q.OrderBy = 0, 0, nil
		page, gerr := store.GraphGroupHeaders(ctx, svc.Store, q, spec)
		if gerr != nil {
			return nil, true, fmt.Errorf("%w: %w", tq.errClass, gerr)
		}
		if page.Truncated {
			return nil, false, nil
		}
		for _, g := range page.Groups {
			k := ""
			if g.Key[0].Present {
				k = g.Key[0].Value
			}
			counts[k] += g.Total
		}
	}
	return breakdownGroups(property, counts, values), true, nil
}

// breakdownGroups turns counts per value into wire groups in list-card
// order ([sortBreakdown]), the same order on both paths.
func breakdownGroups(property string, counts map[string]int, values []string) []v1.ListGroup {
	bd := make([]v1.DashboardGroup, 0, len(counts))
	for k, n := range counts {
		bd = append(bd, v1.DashboardGroup{Value: k, Count: n})
	}
	sortBreakdown(bd, values)
	groups := make([]v1.ListGroup, 0, len(bd))
	for _, g := range bd {
		groups = append(groups, searchGroup(property, g.Value, g.Count))
	}
	return groups
}

// pushableGroupKey reports whether the store can count types per value of
// property exactly, and the declared values to order the groups by when
// there is one type.
func (h *entityReadHandler) pushableGroupKey(
	ctx context.Context, meta *metamodel.Metamodel, types []string, property string,
) (values []string, ok bool) {
	for _, typ := range types {
		def, found := meta.GetEntityDef(typ)
		if !found {
			return nil, false
		}
		pd, declared := def.Properties[property]
		if !declared || slices.Contains(meta.RollupNames(typ), property) || !queryplan.StringShaped(meta, pd) {
			return nil, false
		}
		if !visibleForRead(ctx, h.fields(), typ, property) {
			return nil, false
		}
		if len(types) == 1 {
			values = queryplan.DeclaredValues(meta, def, property)
		}
	}
	return values, true
}

// declaredAnywhere reports whether some entity type declares property.
func declaredAnywhere(meta *metamodel.Metamodel, property string) bool {
	for _, def := range meta.Entities {
		if _, ok := def.Properties[property]; ok {
			return true
		}
	}
	return false
}

// searchGroup is one group of a grouped search count; an empty value is the
// group of hits without one.
func searchGroup(property, value string, total int) v1.ListGroup {
	key := map[string]*string{property: nil}
	if value != "" {
		key[property] = &value
	}
	return v1.ListGroup{Key: key, Total: total, IDs: []string{}}
}

// searchAxis is the axis a search groups on: the property as the one type of
// rows declares it, or a plain axis without declared values when the rows
// are of several types or none.
func searchAxis(meta *metamodel.Metamodel, rows []*entityPkg.Entity, property string) axisProperty {
	if len(rows) > 0 && !slices.ContainsFunc(rows, func(e *entityPkg.Entity) bool { return e.Type != rows[0].Type }) {
		if def, ok := meta.GetEntityDef(rows[0].Type); ok {
			return newAxisProperty(meta, def, property)
		}
	}
	return axisProperty{name: property, title: property}
}
