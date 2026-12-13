package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/relresolve"
)

// Named queries (`queries:`). A collection read that names `query_id` is
// served by the query alone: rela expands it into the filters, query scope,
// sort and condition the query declares, and refuses every request
// parameter the query does not declare. So a query means the same rows on
// every client, and an app depends on its name and params, not on how it is
// written.
//
// Request parameters of a query read:
//
//	query_id=<name>            the query
//	p.<param>=<value>          a declared param; repeat for several values
//	via=<i>&context=<id>       narrow to rows related to <id> by anchor i
//	q=<text>                   search, as on a list read
//	scope_page, scope_tab, anchor  a page tab scope, as on a list read
//	group_by=<facet>[,<facet>] group by declared facets
//	page, per_page, per_group, sort, include, include_content,
//	field_verdicts, comment_counts, world
//
// The expanded read goes through the ordinary list pipeline, so ACL, the
// field gate on filters and sorts, and redaction before the condition all
// apply unchanged.
const (
	queryIDParam   = "query_id"
	queryMarkParam = "query_mark"
	queryParamPfx  = "p."
	anchorParam    = "via"
	contextParam   = "context"

	viewKindQuery     = "queries"
	viewKindQueryMark = "query_marks"
)

var (
	errUnknownQuery = errors.New("unknown query")
	errQueryParam   = errors.New("invalid query parameter")
)

// queryPassThrough are the request parameters a query read keeps as is.
var queryPassThrough = []string{
	"page", "per_page", "per_group", "include", "include_content", "field_verdicts", "comment_counts", "world",
	"q", anchorParam, contextParam, "manual_order", "summary",
	// A configured page's tab scope narrows a query read as it narrows a
	// list read: the operator declared it, and it only removes rows.
	scopePageParam, scopeTabParam, scopeAnchorParam,
}

// expandNamedQuery rewrites a query read into the parameters of an ordinary
// list read. A request without query_id is returned unchanged. The anchor
// params via and context pass through; [resolvePageScope] narrows by them.
func expandNamedQuery(cfg *dataentryconfig.Config, typeName string, in url.Values) (url.Values, error) {
	ids, named := in[queryIDParam]
	if !named {
		return in, nil
	}
	if len(ids) != 1 || ids[0] == "" {
		return nil, fmt.Errorf("%w: query_id must name one query", errQueryParam)
	}
	id := ids[0]
	q, ok := cfg.Queries[id]
	if !ok || q.EntityType != typeName {
		return nil, fmt.Errorf("%w %q for %s", errUnknownQuery, id, typeName)
	}
	out := url.Values{queryIDParam: {id}}
	for key, vals := range in {
		switch {
		case key == queryIDParam, key == "sort":
		case key == groupByParam:
			for f := range strings.SplitSeq(in.Get(key), ",") {
				if !slices.Contains(q.Facets, f) {
					return nil, fmt.Errorf("%w: group_by %q is not a facet of query %q", errQueryParam, f, id)
				}
			}
			out[key] = vals
		case slices.Contains(queryPassThrough, key):
			out[key] = vals
		case strings.HasPrefix(key, queryParamPfx):
		default:
			return nil, fmt.Errorf("%w: %q is not a parameter of query %q", errQueryParam, key, id)
		}
	}
	if _, err := queryAnchorOf(q, in); err != nil {
		return nil, err
	}
	setQueryStatic(out, q)
	if err := setQuerySort(out, q, in.Get("sort")); err != nil {
		return nil, err
	}
	return out, setQueryParams(out, id, q, in)
}

// setQueryStatic sets the query's own filters and scope. Config validation
// refuses an empty filter and a repeated property and operator, so each
// filter has a key of its own.
func setQueryStatic(out url.Values, q dataentryconfig.Query) {
	for _, f := range q.Filters {
		out.Set("filter["+f.Property+"]["+filterOperatorParam(f.Operator)+"]", f.Value)
	}
	if q.QueryScope != "" {
		out.Set(QueryScopeParam, q.QueryScope)
	}
}

// filterOperatorParam maps a config filter operator to its request form.
func filterOperatorParam(op string) string {
	switch op {
	case "=", "==":
		return "eq"
	case "!=":
		return "ne"
	case ">":
		return "gt"
	case ">=":
		return "gte"
	case "<":
		return "lt"
	case "<=":
		return "lte"
	case "~":
		return "contains"
	}
	return op
}

// setQuerySort takes the requested sort when it names only the query's
// facets, sort properties or title; else the query's default.
func setQuerySort(out url.Values, q dataentryconfig.Query, requested string) error {
	allowed := append([]string{"title"}, q.Facets...)
	for _, s := range q.Sort {
		allowed = append(allowed, s.Property)
	}
	if requested != "" {
		for part := range strings.SplitSeq(requested, ",") {
			if !slices.Contains(allowed, strings.TrimPrefix(part, "-")) {
				return fmt.Errorf("%w: sort %q is not a facet or sort of the query", errQueryParam, part)
			}
		}
		out.Set("sort", requested)
		return nil
	}
	parts := make([]string, 0, len(q.Sort))
	for _, s := range q.Sort {
		p := s.Property
		if s.IsDescending() {
			p = "-" + p
		}
		parts = append(parts, p)
	}
	if len(parts) > 0 {
		out.Set("sort", strings.Join(parts, ","))
	}
	return nil
}

// writeNamedQueryError answers a query read [expandNamedQuery] refused.
func writeNamedQueryError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errUnknownQuery) {
		writeV1Error(w, r, http.StatusNotFound, "not_found", err.Error(), "")
		return
	}
	writeV1Error(w, r, http.StatusBadRequest, "invalid_query", err.Error(), "")
}

// setQueryParams applies the declared params of in. Several values take the
// array form of the filter: that is its own key, so the query's static `in`
// filter on the property still applies beside it.
func setQueryParams(out url.Values, id string, q dataentryconfig.Query, in url.Values) error {
	scoped := false
	for key, vals := range in {
		name, ok := strings.CutPrefix(key, queryParamPfx)
		if !ok {
			continue
		}
		p, ok := q.Params[name]
		if !ok {
			return fmt.Errorf("%w: %q is not a parameter of query %q", errQueryParam, name, id)
		}
		vals = nonEmptyValues(vals)
		if len(vals) == 0 {
			continue
		}
		switch p.Kind() {
		case "property":
			if len(vals) == 1 {
				out.Set("filter["+p.Property+"]", vals[0])
			} else {
				out["filter["+p.Property+"][in][]"] = vals
			}
		case "mark", "query_scope":
			on, err := strconv.ParseBool(vals[0])
			if err != nil || len(vals) > 1 {
				return fmt.Errorf("%w: %q takes true or false", errQueryParam, name)
			}
			if !on {
				continue
			}
			if p.Kind() == "mark" {
				out.Add(queryMarkParam, p.Mark)
				continue
			}
			if scoped {
				return fmt.Errorf("%w: at most one query_scope param may be on", errQueryParam)
			}
			scoped = true
			out.Set(QueryScopeParam, p.QueryScope)
		}
	}
	return nil
}

// queryAnchorOf is the anchor a query read narrows by, or nil when it
// names none. via must index one of the query's anchors and come with
// exactly one context.
func queryAnchorOf(q dataentryconfig.Query, in map[string][]string) (*dataentryconfig.QueryAnchor, error) {
	a, c := in[anchorParam], in[contextParam]
	if len(a) == 0 && len(c) == 0 {
		return nil, nil //nolint:nilnil // no anchor named
	}
	i, err := 0, error(nil)
	if len(a) == 1 {
		i, err = strconv.Atoi(a[0])
	}
	if len(a) != 1 || len(c) != 1 || c[0] == "" || err != nil || i < 0 || i >= len(q.Anchors) {
		return nil, fmt.Errorf("%w: via must name one of the query's anchors, with one context", errQueryParam)
	}
	return &q.Anchors[i], nil
}

func nonEmptyValues(vals []string) []string {
	out := vals[:0:0]
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

// queryCondition resolves the condition of a query read: the query's
// `where:` and each mark the read switched on, all of which must hold.
func queryCondition(fn ViewConditionFunc, s *Schema, query map[string][]string) (ViewConditionMatcher, error) {
	id := queryGet(query, queryIDParam)
	q, ok := s.Cfg.Queries[id]
	if !ok {
		return nil, fmt.Errorf("%w %q", errUnknownQuery, id)
	}
	var lookup ViewConditionLookup
	if fn != nil {
		lookup, _ = fn(s.Cfg, s.Meta)
	}
	var parts []ViewConditionMatcher
	if q.Where != "" {
		m := viewConditionFor(lookup, viewKindQuery, id)
		if m == nil {
			return nil, fmt.Errorf("%s[%q]: %w", viewKindQuery, id, errViewConditionNotCompiled)
		}
		parts = append(parts, m)
	}
	for _, mark := range query[queryMarkParam] {
		if _, ok := q.Marks[mark]; !ok {
			return nil, fmt.Errorf("%w: unknown mark %q", errQueryParam, mark)
		}
		key := dataentryconfig.QueryMarkConditionID(id, mark)
		m := viewConditionFor(lookup, viewKindQueryMark, key)
		if m == nil {
			return nil, fmt.Errorf("%s[%q]: %w", viewKindQueryMark, key, errViewConditionNotCompiled)
		}
		parts = append(parts, m)
	}
	switch len(parts) {
	case 0:
		return nil, nil //nolint:nilnil // no condition
	case 1:
		return parts[0], nil
	}
	return allMatcher(parts), nil
}

// allMatcher holds when every part holds. It offers no store lowering, so a
// read with more than one condition takes the Go path, which is always
// correct.
type allMatcher []ViewConditionMatcher

func (a allMatcher) MatchPage(
	ctx context.Context, rows []*entityPkg.Entity, gate relresolve.Gate, match relresolve.Match,
) ([]bool, error) {
	out := make([]bool, len(rows))
	for i := range out {
		out[i] = true
	}
	for _, m := range a {
		v, err := m.MatchPage(ctx, rows, gate, match)
		if err != nil {
			return nil, err
		}
		for i := range out {
			out[i] = out[i] && v[i]
		}
	}
	return out, nil
}
