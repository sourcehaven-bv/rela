package httpapi

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/queryplan"
	"github.com/Sourcehaven-BV/rela/internal/store"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// Grouped list reads (TKT-DHT6IZS). `group_by=status,priority&per_group=30`
// answers a board in one request: every group's total and its first rows.
// The rows are the list's own, gated and narrowed exactly as a page is, so a
// total counts only rows the principal reads. A group key must be visible on
// every row (gateListQuery), or the group a row sits in would disclose it.

const (
	groupByParam    = "group_by"
	perGroupParam   = "per_group"
	defaultPerGroup = 25
	// groupedRowBudget caps the rows one grouped read serves, so per_group
	// and the group count cannot multiply into a very large response.
	groupedRowBudget = 1000
)

// errBadGroup marks an invalid `group_by` or `per_group`; HTTP 400.
var errBadGroup = errors.New("invalid group parameter")

// groupByNames returns the property names of query's `group_by`, as written.
func groupByNames(query map[string][]string) []string {
	raw := queryGet(query, groupByParam)
	if raw == "" {
		return nil
	}
	names := strings.Split(raw, ",")
	for i, n := range names {
		names[i] = strings.TrimSpace(n)
	}
	return names
}

// groupSpecFor validates a grouped read's parameters against typeName's
// declared properties. ok is false when query asks for no grouping.
func groupSpecFor(
	meta *metamodel.Metamodel, typeName string, query map[string][]string,
) (spec store.GroupSpec, ok bool, err error) {
	names := groupByNames(query)
	if names == nil {
		_, emptyGroupBy := query[groupByParam]
		_, strayPerGroup := query[perGroupParam]
		if emptyGroupBy || strayPerGroup {
			return store.GroupSpec{}, true, fmt.Errorf("%w: per_group needs a non-empty group_by", errBadGroup)
		}
		return store.GroupSpec{}, false, nil
	}
	if p, _ := strconv.Atoi(queryGet(query, "page")); p > 1 {
		return store.GroupSpec{}, true, fmt.Errorf("%w: page with group_by; page a group with an eq filter", errBadGroup)
	}
	if _, set := query["per_page"]; set {
		return store.GroupSpec{}, true, fmt.Errorf("%w: per_page with group_by; use per_group", errBadGroup)
	}
	if len(names) > store.MaxGroupBy {
		return store.GroupSpec{}, true, fmt.Errorf("%w: at most %d group_by properties", errBadGroup, store.MaxGroupBy)
	}
	def, found := meta.GetEntityDef(typeName)
	if !found {
		return store.GroupSpec{}, true, fmt.Errorf("%w: unknown type %q", errBadGroup, typeName)
	}
	rollups := meta.RollupNames(typeName)
	for i, name := range names {
		pd, declared := def.Properties[name]
		switch {
		case name == "" || slices.Contains(names[:i], name):
			return store.GroupSpec{}, true, fmt.Errorf("%w: empty or repeated group_by property", errBadGroup)
		case !declared || slices.Contains(rollups, name) || !queryplan.StringShaped(meta, pd):
			return store.GroupSpec{}, true, fmt.Errorf(
				"%w: %q is not a stored scalar property of %q", errBadGroup, name, typeName)
		}
		spec.By = append(spec.By, store.OrderSpec{Property: name, Values: queryplan.DeclaredValues(meta, def, name)})
	}
	spec.PerGroup, spec.MaxGroups = defaultPerGroup, store.MaxGroupCount
	if raw, set := query[perGroupParam]; set && len(raw) > 0 {
		n, convErr := strconv.Atoi(raw[0])
		if convErr != nil || n < 0 || n > store.MaxPerGroup {
			return store.GroupSpec{}, true, fmt.Errorf("%w: per_group must be 0..%d", errBadGroup, store.MaxPerGroup)
		}
		spec.PerGroup = n
	}
	if spec.PerGroup > 0 {
		spec.MaxGroups = min(store.MaxGroupCount, groupedRowBudget/spec.PerGroup)
	}
	return spec, true, nil
}

// listGroups is [listPipeline.listPage] for a grouped read. A request the
// store can page answers in one grouped read of the pushed query; any other
// groups the Go pipeline's full, gated, sorted set. rows is every group's
// rows in group order.
func (p *listPipeline) listGroups(
	ctx context.Context, typeName string, query map[string][]string, spec store.GroupSpec,
) (page store.GroupPage, rows []*entityPkg.Entity, err error) {
	state := p.schema()
	gated, err := p.gate(ctx, state, typeName, query)
	if err != nil {
		return store.GroupPage{}, nil, err
	}
	ctx, n, err := p.narrowing(ctx, state, typeName, query)
	if err != nil {
		return store.GroupPage{}, nil, err
	}
	manualID, manual := manualListFor(state, query)
	orders := p.listOrder()
	if orders == nil {
		manual = nil
	}
	if plan, empty, ok := n.pushdownPlan(ctx, typeName, gated, 1, 1); ok && manual == nil {
		if empty {
			return store.GroupPage{}, nil, nil
		}
		q := plan.query
		q.Limit, q.Offset = 0, 0
		page, err = store.GraphGroupHeaders(ctx, p.services().Store, q, spec)
		if err != nil {
			return store.GroupPage{}, nil, fmt.Errorf("%w: %w", plan.errClass, err)
		}
		return page, groupEntities(page, nil), nil
	}
	all, ordering, err := p.scopedSortedEntitiesScoped(ctx, typeName, gated, n.scope)
	if err != nil {
		return store.GroupPage{}, nil, err
	}
	if n.cond != nil {
		ctx = primeVerdicts(ctx, p.fields(), all)
	}
	all, err = applyViewCondition(ctx, all, n.cond, suggestionRedactor(p.affordances()), p.services().Store)
	if err != nil {
		return store.GroupPage{}, nil, err
	}
	if manual != nil && ordering == nil {
		all = applyManualOrder(ctx, orders, manualID, manual, all)
	}
	headers := make([]store.EntityHeader, len(all))
	byRef := make(map[entityPkg.Ref]*entityPkg.Entity, len(all))
	for i, e := range all {
		headers[i] = store.HeaderOf(e)
		byRef[e.Ref()] = e
	}
	page = store.GroupRows(headers, spec)
	return page, groupEntities(page, byRef), nil
}

// groupEntities lists the rows of page in group order: the entities of
// byRef, or entities built from the headers when byRef is nil.
func groupEntities(page store.GroupPage, byRef map[entityPkg.Ref]*entityPkg.Entity) []*entityPkg.Entity {
	var out []*entityPkg.Entity
	for _, g := range page.Groups {
		for _, h := range g.Rows {
			if byRef != nil {
				out = append(out, byRef[entityPkg.Ref{ID: h.ID, Face: h.Face}])
				continue
			}
			out = append(out, headerEntity(h))
		}
	}
	return out
}

// groupsWire is page as [v1.ListMeta.Groups], keyed by the spec's
// properties, with the sum of the group totals.
func groupsWire(page store.GroupPage, spec store.GroupSpec) (groups []v1.ListGroup, total int) {
	groups = make([]v1.ListGroup, 0, len(page.Groups))
	for _, g := range page.Groups {
		key := make(map[string]*string, len(spec.By))
		for i, k := range spec.By {
			if g.Key[i].Present {
				v := g.Key[i].Value
				key[k.Property] = &v
				continue
			}
			key[k.Property] = nil
		}
		ids := make([]string, len(g.Rows))
		for i, h := range g.Rows {
			ids[i] = h.ID
		}
		groups = append(groups, v1.ListGroup{Key: key, Total: g.Total, IDs: ids})
		total += g.Total
	}
	return groups, total
}
