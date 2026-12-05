package httpapi

import (
	"cmp"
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

// searchGroups counts the hits of a search per value of one property, as a
// dashboard query card's breakdown draws them: `/_search?q=...&group_by=p`.
// It counts every hit the principal reads, not only the served page.
//
// A structured query the store can plan, over a stored string-shaped
// property visible on every row, is counted in the store: one grouped read
// per type, counts only. Any other query counts its hits in Go after one
// redaction; a free text search counts the hits within its relevance cap, as
// meta.total does, and other Go-path queries refuse over maxSearchGroupRows
// hits. A hidden value counts in no group and makes partial true. The
// result is per principal and is not cached.
func (h *entityReadHandler) searchGroups(
	ctx context.Context, query, exactType, property string,
) (groups []v1.ListGroup, partial bool, err error) {
	svc := h.services()
	if plan, scope, ok := structuredPlan(ctx, svc, query, exactType); ok {
		if len(scope) == 0 {
			return []v1.ListGroup{}, false, nil
		}
		counted, pushed, perr := h.searchGroupsPushed(ctx, svc, plan, scope, property)
		if perr != nil || pushed {
			return counted, false, perr
		}
	}
	rows, cut, err := h.queries().executeQueryCut(ctx, query, queryOptions{exactType: exactType})
	if err != nil {
		return nil, false, err
	}
	if exactType != "" {
		rows = slices.DeleteFunc(rows, func(e *entityPkg.Entity) bool { return e.Type != exactType })
	}
	if !cut && len(rows) > maxSearchGroupRows {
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
// principal on some row, which the Go path folds out after redaction. A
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
	var order []string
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
			if _, seen := counts[k]; !seen {
				order = append(order, k)
			}
			counts[k] += g.Total
		}
	}
	if len(queries) > 1 {
		sortByCount(order, counts)
	}
	groups = make([]v1.ListGroup, 0, len(order))
	for _, k := range order {
		groups = append(groups, searchGroup(property, k, counts[k]))
	}
	return groups, true, nil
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
		if !h.fields().FieldVisibleOnEveryRow(ctx, typ, property) {
			return nil, false
		}
		if len(types) == 1 {
			values = queryplan.DeclaredValues(meta, def, property)
		}
	}
	return values, true
}

// sortByCount orders group values by count, most first, with the empty
// value last.
func sortByCount(order []string, counts map[string]int) {
	slices.SortStableFunc(order, func(a, b string) int {
		if (a == "") != (b == "") {
			if a == "" {
				return 1
			}
			return -1
		}
		return cmp.Compare(counts[b], counts[a])
	})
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
