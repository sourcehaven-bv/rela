package httpapi

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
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
//
// Two options need every row of a group, not only the rows a group lists,
// and so take the Go path: `summary=count,sum:amount` adds the aggregates of
// a kanban's `column_summary:` to each group, and a `group_by` that names a
// single-valued outgoing relation groups the rows by the one target they
// link to, as a `columns_from` board does. The summaries fold the redacted
// rows of the group, so a value hidden from the principal is left out and
// marks the summary partial. A row whose target the principal cannot read is
// in the group without a key.

const (
	groupByParam  = "group_by"
	perGroupParam = "per_group"
	summaryParam  = "summary"
	// maxGroupSummaries caps the summaries of one grouped read: each folds
	// every row of every group.
	maxGroupSummaries = 8
	defaultPerGroup   = 25
	// groupedRowBudget caps the rows one grouped read serves, so per_group
	// and the group count cannot multiply into a very large response.
	groupedRowBudget = 1000
)

// errBadGroup marks an invalid `group_by` or `per_group`; HTTP 400.
var errBadGroup = errors.New("invalid group parameter")

// errGroupTooLarge marks a grouped read that must fold every row of the list
// ([groupRequest.needsEveryRow]) over more than maxGroupFoldRows rows; HTTP
// 422. It bounds the redaction and fold work and the summaries' cost.
var errGroupTooLarge = errors.New("too many rows to summarize")

// maxGroupFoldRows is the most rows a grouped read folds. A variable so a
// test can lower it.
var maxGroupFoldRows = 20000

// groupRequest is a grouped read: the store spec, the relation its one key
// names (empty when every key is a property), and the summaries to add to
// each group.
type groupRequest struct {
	spec      store.GroupSpec
	relation  string
	summaries []dataentryconfig.Summary
}

// needsEveryRow reports whether the read must see every row of a group: a
// relation key, or a summary other than count, which the store's group
// totals answer.
func (g groupRequest) needsEveryRow() bool {
	if g.relation != "" {
		return true
	}
	for _, sm := range g.summaries {
		if sm.Function != dataentryconfig.SummaryCount {
			return true
		}
	}
	return false
}

// countSummaries answers summaries that are all count from page's group
// totals.
func countSummaries(page store.GroupPage, sums []dataentryconfig.Summary) [][]v1.GroupSummary {
	if len(sums) == 0 {
		return nil
	}
	out := make([][]v1.GroupSummary, len(page.Groups))
	for gi, g := range page.Groups {
		out[gi] = make([]v1.GroupSummary, len(sums))
		for si, sm := range sums {
			out[gi][si] = v1.GroupSummary{Function: string(sm.Function), Value: strconv.Itoa(g.Total)}
		}
	}
	return out
}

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
// declared properties and relations. ok is false when query asks for no
// grouping.
func groupSpecFor(
	meta *metamodel.Metamodel, typeName string, query map[string][]string,
) (req groupRequest, ok bool, err error) {
	names := groupByNames(query)
	if names == nil {
		_, emptyGroupBy := query[groupByParam]
		_, strayPerGroup := query[perGroupParam]
		_, straySummary := query[summaryParam]
		if emptyGroupBy || strayPerGroup || straySummary {
			return groupRequest{}, true, fmt.Errorf("%w: per_group and summary need a non-empty group_by", errBadGroup)
		}
		return groupRequest{}, false, nil
	}
	if p, _ := strconv.Atoi(queryGet(query, "page")); p > 1 {
		return groupRequest{}, true, fmt.Errorf("%w: page with group_by; page a group with an eq filter", errBadGroup)
	}
	if _, set := query["per_page"]; set {
		return groupRequest{}, true, fmt.Errorf("%w: per_page with group_by; use per_group", errBadGroup)
	}
	if len(names) > store.MaxGroupBy {
		return groupRequest{}, true, fmt.Errorf("%w: at most %d group_by properties", errBadGroup, store.MaxGroupBy)
	}
	def, found := meta.GetEntityDef(typeName)
	if !found {
		return groupRequest{}, true, fmt.Errorf("%w: unknown type %q", errBadGroup, typeName)
	}
	if req, err = groupKeys(meta, def, typeName, names); err != nil {
		return groupRequest{}, true, err
	}
	if req.summaries, err = groupSummariesFor(def, typeName, query); err != nil {
		return groupRequest{}, true, err
	}
	req.spec.PerGroup, req.spec.MaxGroups = defaultPerGroup, store.MaxGroupCount
	if raw, set := query[perGroupParam]; set && len(raw) > 0 {
		n, convErr := strconv.Atoi(raw[0])
		if convErr != nil || n < 0 || n > store.MaxPerGroup {
			return groupRequest{}, true, fmt.Errorf("%w: per_group must be 0..%d", errBadGroup, store.MaxPerGroup)
		}
		req.spec.PerGroup = n
	}
	if req.spec.PerGroup > 0 {
		req.spec.MaxGroups = min(store.MaxGroupCount, groupedRowBudget/req.spec.PerGroup)
	}
	return req, true, nil
}

// groupKeys reads the group keys: stored scalar properties of typeName, or
// one single-valued outgoing relation, alone.
func groupKeys(
	meta *metamodel.Metamodel, def *metamodel.EntityDef, typeName string, names []string,
) (groupRequest, error) {
	var req groupRequest
	rollups := meta.RollupNames(typeName)
	for i, name := range names {
		pd, declared := def.Properties[name]
		switch {
		case name == "" || slices.Contains(names[:i], name):
			return groupRequest{}, fmt.Errorf("%w: empty or repeated group_by property", errBadGroup)
		case !declared && groupRelation(meta, typeName, name):
			if len(names) > 1 {
				return groupRequest{}, fmt.Errorf("%w: a relation key cannot be combined with other keys", errBadGroup)
			}
			req.relation = name
		case !declared || slices.Contains(rollups, name) || !queryplan.StringShaped(meta, pd):
			return groupRequest{}, fmt.Errorf(
				"%w: %q is not a stored scalar property or a single-valued relation of %q", errBadGroup, name, typeName)
		}
		var values []string
		if req.relation == "" {
			values = queryplan.DeclaredValues(meta, def, name)
		}
		req.spec.By = append(req.spec.By, store.OrderSpec{Property: name, Values: values})
	}
	return req, nil
}

// groupRelation reports whether relation is one a `columns_from` board may
// group by: it starts at typeName and declares max_outgoing: 1.
func groupRelation(meta *metamodel.Metamodel, typeName, relation string) bool {
	rel, ok := meta.GetRelationDef(relation)
	return ok && slices.Contains(rel.From, typeName) && rel.MaxOutgoing != nil && *rel.MaxOutgoing == 1
}

// groupSummariesFor reads and validates the `summary` parameter.
func groupSummariesFor(
	def *metamodel.EntityDef, typeName string, query map[string][]string,
) ([]dataentryconfig.Summary, error) {
	if _, set := query[summaryParam]; !set {
		return nil, nil
	}
	raw := queryGet(query, summaryParam)
	sums, err := dataentryconfig.ParseSummaries(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errBadGroup, err)
	}
	if len(sums) > maxGroupSummaries {
		return nil, fmt.Errorf("%w: at most %d summaries", errBadGroup, maxGroupSummaries)
	}
	for i, sm := range sums {
		if slices.Contains(sums[:i], sm) {
			return nil, fmt.Errorf("%w: summary %s:%s is repeated", errBadGroup, sm.Function, sm.Property)
		}
	}
	if problems := dataentryconfig.SummaryProblems(summaryParam, sums, typeName, def); len(problems) > 0 {
		return nil, fmt.Errorf("%w: %s", errBadGroup, strings.Join(problems, "; "))
	}
	return sums, nil
}

// groupedRows is a grouped read's answer: the store's page, every group's
// rows in group order, and per group (parallel to page.Groups) the
// summaries the request asked for.
type groupedRows struct {
	page      store.GroupPage
	rows      []*entityPkg.Entity
	summaries [][]v1.GroupSummary
}

// listGroups is [listPipeline.listPageIn] for a grouped read. A request the
// store can page answers in one grouped read of the pushed query; any other,
// and any that needs every row of a group ([groupRequest.needsEveryRow]),
// groups the Go pipeline's full, gated, sorted set. A non-nil reach narrows
// the rows to those ids, as on [gatedListQuery], and keeps the read off the
// store path.
func (p *listPipeline) listGroups(
	ctx context.Context, state *Schema, typeName string, query map[string][]string, reach map[string]bool,
	req groupRequest,
) (groupedRows, error) {
	gated, err := p.gate(ctx, state, typeName, query)
	if err != nil {
		return groupedRows{}, err
	}
	gated.reach = reach
	ctx, n, err := p.narrowing(ctx, p.conditions(), state, typeName, query)
	if err != nil {
		return groupedRows{}, err
	}
	manualID, manual := manualListFor(state, query)
	orders := p.listOrder()
	if orders == nil {
		manual = nil
	}
	if plan, empty, ok := n.pushdownPlan(ctx, typeName, gated, 1, 1); ok && manual == nil && !req.needsEveryRow() {
		if empty {
			return groupedRows{}, nil
		}
		q := plan.query
		q.Limit, q.Offset = 0, 0
		page, gerr := store.GraphGroupHeaders(ctx, p.services().Store, q, req.spec)
		if gerr != nil {
			return groupedRows{}, fmt.Errorf("%w: %w", plan.errClass, gerr)
		}
		return groupedRows{
			page: page, rows: groupEntities(page, nil), summaries: countSummaries(page, req.summaries),
		}, nil
	}
	all, ordering, err := p.scopedSortedEntitiesScoped(ctx, typeName, gated, n.scope)
	if err != nil {
		return groupedRows{}, err
	}
	if n.cond != nil {
		ctx = primeVerdicts(ctx, p.fields(), all)
	}
	all, err = applyViewCondition(ctx, all, n.cond, suggestionRedactor(p.affordances()), p.services().Store)
	if err != nil {
		return groupedRows{}, err
	}
	if req.needsEveryRow() && len(all) > maxGroupFoldRows {
		return groupedRows{}, fmt.Errorf("%w: %d rows match, at most %d; narrow the list with a filter",
			errGroupTooLarge, len(all), maxGroupFoldRows)
	}
	if manual != nil && ordering == nil {
		all = applyManualOrder(ctx, orders, manualID, manual, all)
	}
	headers, err := p.groupHeaders(ctx, all, req.relation)
	if err != nil {
		return groupedRows{}, err
	}
	byRef := make(map[entityPkg.Ref]*entityPkg.Entity, len(all))
	for _, e := range all {
		byRef[e.Ref()] = e
	}
	out := groupedRows{page: store.GroupRows(headers, req.spec)}
	out.rows = groupEntities(out.page, byRef)
	if len(req.summaries) > 0 {
		if out.summaries, err = p.groupSummaries(ctx, state.Meta, typeName, all, headers, out.page, req); err != nil {
			return groupedRows{}, err
		}
	}
	return out, nil
}

// groupHeaders returns the header of each row to group. With a relation
// key, a header's properties hold only that key: the id of the one target
// the row links to over relation, when the principal reads that target.
func (p *listPipeline) groupHeaders(
	ctx context.Context, rows []*entityPkg.Entity, relation string,
) ([]store.EntityHeader, error) {
	headers := make([]store.EntityHeader, len(rows))
	for i, e := range rows {
		headers[i] = store.HeaderOf(e)
	}
	if relation == "" || len(rows) == 0 {
		return headers, nil
	}
	targets, err := p.relationGroupTargets(ctx, rows, relation)
	if err != nil {
		return nil, err
	}
	for i := range headers {
		headers[i].Properties = map[string]any{}
		if t, ok := targets[headers[i].ID]; ok {
			headers[i].Properties[relation] = t
		}
	}
	return headers, nil
}

// relationGroupTargets maps each row id to the target it links to over
// relation: one edge query and one gated header read for the whole set. A
// target the principal cannot read is left out, so the row has no key. A row
// with several served targets takes the lowest id, so the answer is stable.
func (p *listPipeline) relationGroupTargets(
	ctx context.Context, rows []*entityPkg.Entity, relation string,
) (map[string]string, error) {
	svc := p.services()
	edges, targetIDs, err := relationFilterEdges(ctx, svc, rows, relation, dataentryconfig.DirectionOutgoing)
	if err != nil {
		return nil, fmt.Errorf("%w: group by relation %q: %w", errListLoad, relation, err)
	}
	if len(targetIDs) == 0 {
		return map[string]string{}, nil
	}
	served, err := p.visible().servedIDsStrict(ctx, targetIDs)
	if err != nil {
		return nil, fmt.Errorf("%w: group by relation %q: %w", errListLoad, relation, err)
	}
	out := make(map[string]string, len(rows))
	for _, c := range servedFilterNeighbors(svc.Meta, edges, served, dataentryconfig.DirectionOutgoing) {
		if have, ok := out[c.rowID]; !ok || c.head.ID < have {
			out[c.rowID] = c.head.ID
		}
	}
	return out, nil
}

// groupSummaries folds req's summaries over every row of each group of
// page. The rows are redacted once, with the roll-ups the summaries read,
// before they fold (see the AGENTS.md rule on aggregates).
func (p *listPipeline) groupSummaries(
	ctx context.Context, meta *metamodel.Metamodel, typeName string, raw []*entityPkg.Entity,
	headers []store.EntityHeader, page store.GroupPage, req groupRequest,
) ([][]v1.GroupSummary, error) {
	def, ok := meta.GetEntityDef(typeName)
	if !ok {
		return nil, fmt.Errorf("%w: summaries of unknown type %q", errListLoad, typeName)
	}
	props := make([]string, 0, len(req.summaries))
	for _, sm := range req.summaries {
		if sm.Property != "" {
			props = append(props, sm.Property)
		}
	}
	rows := redactedWithRollups(ctx, affRedactor{aff: p.affordances}, p.rollups(), typeName, raw, props...)
	members := make(map[string][]*entityPkg.Entity, len(page.Groups))
	for i, h := range headers {
		k := groupKeyText(store.GroupKey(h.Properties, req.spec.By))
		members[k] = append(members[k], rows[i])
	}
	out := make([][]v1.GroupSummary, len(page.Groups))
	for gi, g := range page.Groups {
		in := members[groupKeyText(g.Key)]
		sums := make([]v1.GroupSummary, len(req.summaries))
		for si, sm := range req.summaries {
			sums[si] = v1.GroupSummary{Function: string(sm.Function), Property: sm.Property}
			if sm.Function == dataentryconfig.SummaryCount {
				sums[si].Value = strconv.Itoa(len(in))
				continue
			}
			var v any
			v, sums[si].Partial = foldSummary(sm.Function, meta, def, sm.Property, in)
			sums[si].Value = summaryText(v)
		}
		out[gi] = sums
	}
	return out, nil
}

// summaryText writes a folded summary value as wire text: a float in plain
// decimal, never exponent form, nil as "".
func summaryText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// groupKeyText is a group key as one map key. Each value is prefixed with
// its length, so no two keys write the same text.
func groupKeyText(key []store.GroupValue) string {
	var b strings.Builder
	for _, v := range key {
		if !v.Present {
			b.WriteString("-;")
			continue
		}
		b.WriteString(strconv.Itoa(len(v.Value)))
		b.WriteByte(':')
		b.WriteString(v.Value)
	}
	return b.String()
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

// groupsWire is a grouped read as [v1.ListMeta.Groups], keyed by the spec's
// keys, with the sum of the group totals.
func groupsWire(res groupedRows, spec store.GroupSpec) (groups []v1.ListGroup, total int) {
	groups = make([]v1.ListGroup, 0, len(res.page.Groups))
	for gi, g := range res.page.Groups {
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
		lg := v1.ListGroup{Key: key, Total: g.Total, IDs: ids}
		if gi < len(res.summaries) {
			lg.Summaries = res.summaries[gi]
		}
		groups = append(groups, lg)
		total += g.Total
	}
	return groups, total
}
