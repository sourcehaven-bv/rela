package httpapi

import (
	"context"
	"errors"
	"fmt"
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
}

// expandNamedQuery rewrites a query read into the parameters of an ordinary
// list read. A request without query_id is returned unchanged. served
// answers whether the principal may read an entity id; a context the
// principal cannot read gives empty=true, so it reads as "no rows" and does
// not disclose whether the entity exists.
func expandNamedQuery(
	ctx context.Context, cfg *dataentryconfig.Config, typeName string, in url.Values,
	served func(ctx context.Context, id string) (bool, error),
) (out url.Values, empty bool, err error) {
	id := in.Get(queryIDParam)
	if id == "" {
		return in, false, nil
	}
	q, ok := cfg.Queries[id]
	if !ok || q.EntityType != typeName {
		return nil, false, fmt.Errorf("%w %q for %s", errUnknownQuery, id, typeName)
	}
	out = url.Values{queryIDParam: {id}}
	for key, vals := range in {
		switch {
		case key == queryIDParam, key == "sort", key == anchorParam, key == contextParam:
		case key == groupByParam:
			for _, f := range strings.Split(in.Get(key), ",") {
				if !slices.Contains(q.Facets, f) {
					return nil, false, fmt.Errorf("%w: group_by %q is not a facet of query %q", errQueryParam, f, id)
				}
			}
			out[key] = vals
		case slices.Contains(queryPassThrough, key):
			out[key] = vals
		case strings.HasPrefix(key, queryParamPfx):
		default:
			return nil, false, fmt.Errorf("%w: %q is not a parameter of query %q", errQueryParam, key, id)
		}
	}
	setQueryStatic(out, q)
	if err := setQuerySort(out, q, in.Get("sort")); err != nil {
		return nil, false, err
	}
	if err := setQueryParams(out, id, q, in); err != nil {
		return nil, false, err
	}
	empty, err = setQueryAnchor(ctx, out, q, in, served)
	return out, empty, err
}

func setQueryStatic(out url.Values, q dataentryconfig.Query) {
	for _, f := range q.Filters {
		if f.Property == "" || f.Operator == "" || f.Value == "" {
			continue
		}
		op := filterOperatorParam(f.Operator)
		key := "filter[" + f.Property + "][" + op + "]"
		if have := out.Get(key); have != "" {
			out.Set(key, have+","+f.Value)
		} else {
			out.Set(key, f.Value)
		}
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
		for _, part := range strings.Split(requested, ",") {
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
				out.Set("filter["+p.Property+"][in]", strings.Join(vals, ","))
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

func setQueryAnchor(
	ctx context.Context, out url.Values, q dataentryconfig.Query, in url.Values,
	served func(ctx context.Context, id string) (bool, error),
) (empty bool, err error) {
	a, c := in.Get(anchorParam), in.Get(contextParam)
	if a == "" && c == "" {
		return false, nil
	}
	i, err := strconv.Atoi(a)
	if err != nil || i < 0 || i >= len(q.Anchors) || c == "" {
		return false, fmt.Errorf("%w: via must name one of the query's anchors, with a context", errQueryParam)
	}
	ok, err := served(ctx, c)
	if err != nil {
		return false, err
	}
	if !ok {
		return true, nil
	}
	out.Set("filter["+q.Anchors[i].Relation+"]", c)
	return false, nil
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
