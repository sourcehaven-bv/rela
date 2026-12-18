package httpapi

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/relresolve"
	"github.com/Sourcehaven-BV/rela/internal/store"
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
//	field_verdicts, comment_counts, world, as_of
//
// The expanded read goes through the ordinary list pipeline, so ACL, the
// field gate on filters and sorts, and redaction before the condition all
// apply unchanged.
const (
	presentationListParam = "presentation_list"
	queryIDParam          = "query_id"
	queryMarkParam        = "query_mark"
	queryParamPfx         = "p."
	anchorParam           = "via"
	contextParam          = "context"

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
	AsOfParam, "q", anchorParam, contextParam, "manual_order", "summary",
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
	if !ok || q.IsMultiType() || q.EntityType != typeName {
		return nil, fmt.Errorf("%w %s for %s", errUnknownQuery, quoteParam(id), typeName)
	}
	if !in.Has(presentationListParam) {
		return expandQuery(id, q, in, true)
	}
	names := in[presentationListParam]
	list := cfg.Lists[in.Get(presentationListParam)]
	if len(names) != 1 || names[0] == "" || list.EntityType != typeName || list.IsMultiType() {
		return nil, fmt.Errorf("%w: presentation_list must name one list of %s", errQueryParam, typeName)
	}
	params := maps.Clone(in)
	delete(params, presentationListParam)
	out, err := expandQuery(id, q, params, true)
	if err != nil {
		return nil, err
	}
	out[presentationListParam] = names
	return out, nil
}

// expandQuery is [expandNamedQuery] for query q named id. sortsTitle says
// whether the read may sort on title when q does not name it.
func expandQuery(id string, q dataentryconfig.Query, in url.Values, sortsTitle bool) (url.Values, error) {
	out := url.Values{queryIDParam: {id}}
	for key, vals := range in {
		switch {
		case key == queryIDParam, key == "sort":
		case key == groupByParam:
			for f := range strings.SplitSeq(in.Get(key), ",") {
				if !slices.Contains(q.Facets, f) {
					return nil, fmt.Errorf("%w: group_by %s is not a facet of query %q", errQueryParam, quoteParam(f), id)
				}
			}
			out[key] = vals
		case slices.Contains(queryPassThrough, key):
			out[key] = vals
		case strings.HasPrefix(key, queryParamPfx):
		default:
			return nil, fmt.Errorf("%w: %s is not a parameter of query %q", errQueryParam, quoteParam(key), id)
		}
	}
	if _, err := queryAnchorOf(q, in); err != nil {
		return nil, err
	}
	if _, err := relationParamIDs(q, in); err != nil {
		return nil, err
	}
	setQueryStatic(out, q)
	if err := setQuerySort(out, q, in.Get("sort"), sortsTitle); err != nil {
		return nil, err
	}
	return out, setQueryParams(out, id, q, in)
}

// strictQuery parses the query of u. It refuses a query with a part it cannot
// parse, which [url.URL.Query] leaves out: a dropped parameter would select
// more rows than the client asked.
func strictQuery(u *url.URL) (url.Values, error) {
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, fmt.Errorf("%w: the query string is malformed", errQueryParam)
	}
	if err := queryTextError(query); err != nil {
		return nil, fmt.Errorf("%w: %w", errQueryParam, err)
	}
	return query, nil
}

// queryTextError refuses a value that is not valid text: PostgreSQL stores no
// such text, so a read with it fails there.
func queryTextError(in url.Values) error {
	for _, key := range slices.Sorted(maps.Keys(in)) {
		for _, v := range in[key] {
			if !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
				return fmt.Errorf("%s is not valid text", quoteParam(key))
			}
		}
	}
	return nil
}

// quoteParam quotes text of a request for an error message, shortened.
func quoteParam(s string) string {
	const longest = 64
	if r := []rune(s); len(r) > longest {
		s = string(r[:longest]) + "…"
	}
	return strconv.Quote(s)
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
// facets or sort properties, or title when sortsTitle; else the query's
// default.
func setQuerySort(out url.Values, q dataentryconfig.Query, requested string, sortsTitle bool) error {
	allowed := slices.Clone(q.Facets)
	if sortsTitle {
		allowed = append(allowed, "title")
	}
	for _, s := range q.Sort {
		allowed = append(allowed, s.Property)
	}
	if requested != "" {
		for part := range strings.SplitSeq(requested, ",") {
			if !slices.Contains(allowed, strings.TrimPrefix(part, "-")) {
				return fmt.Errorf("%w: sort %s is not a facet or sort of the query", errQueryParam, quoteParam(part))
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

// replaceHiddenSort orders a query read by id when the query's own sort names
// a property the reader does not see on every row of one of types. It returns
// those properties; asked is the request. A sort the request names stays, so
// the field gate refuses it. The sort is replaced rather than removed, because
// a read without one can follow the order of a relation.
func replaceHiddenSort(
	ctx context.Context, fields fieldVisibility, types []string, asked, expanded url.Values,
) (hidden []string) {
	if asked.Get("sort") != "" {
		return nil
	}
	for _, spec := range parseSortParam(expanded) {
		if filter.IsVirtualSortProperty(spec.Property) {
			continue
		}
		hides := func(t string) bool { return !fields.FieldVisibleOnEveryRow(ctx, t, spec.Property) }
		if slices.ContainsFunc(types, hides) {
			hidden = append(hidden, spec.Property)
		}
	}
	if len(hidden) > 0 {
		expanded.Set("sort", idSortKey)
	}
	return hidden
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
			return fmt.Errorf("%w: %s is not a parameter of query %q", errQueryParam, quoteParam(name), id)
		}
		vals = nonEmptyValues(vals)
		if len(vals) == 0 {
			continue
		}
		switch p.Kind() {
		case dataentryconfig.QueryParamRelation:
			continue
		case dataentryconfig.QueryParamProperty:
			if len(vals) == 1 {
				out.Set("filter["+p.Property+"]", vals[0])
			} else {
				out["filter["+p.Property+"][in][]"] = vals
			}
		case dataentryconfig.QueryParamMark, dataentryconfig.QueryParamQueryScope:
			on, err := strconv.ParseBool(vals[0])
			if err != nil || len(vals) > 1 {
				return fmt.Errorf("%w: %q takes true or false", errQueryParam, name)
			}
			if !on {
				continue
			}
			if p.Kind() == dataentryconfig.QueryParamMark {
				out.Add(queryMarkParam, p.Mark)
				continue
			}
			if scoped {
				return fmt.Errorf("%w: at most one query_scope param may be on", errQueryParam)
			}
			scoped = true
			out.Set(QueryScopeParam, p.QueryScope)
		default:
			return fmt.Errorf("%w: param %q of query %q has no kind", errQueryParam, name, id)
		}
	}
	return nil
}

const (
	// maxRelationParamIDs caps the ids in all relation params of one read:
	// each costs a gated read and a relation query.
	maxRelationParamIDs = 20
	// maxRelationParamIDBytes caps the length of one id of a relation param.
	maxRelationParamIDBytes = 256
)

// relationParamIDs returns the ids each relation param of q names in in, by
// param name. A value may hold several ids, separated by commas; an entity id
// holds none. Ids are trimmed, empty ones are left out, and a repeated id
// counts once. A param without ids is not in the result. The limits depend on
// the request text only, and the scan stops at the first id over a limit, so
// a long value costs no more than the ids before it.
func relationParamIDs(q dataentryconfig.Query, in map[string][]string) (map[string][]string, error) {
	out := map[string][]string{}
	count := 0
	for _, key := range slices.Sorted(maps.Keys(in)) {
		name, ok := strings.CutPrefix(key, queryParamPfx)
		if !ok || q.Params[name].Kind() != dataentryconfig.QueryParamRelation {
			continue
		}
		var ids []string
		seen := map[string]bool{}
		for _, v := range in[key] {
			for id := range strings.SplitSeq(v, ",") {
				id = strings.TrimSpace(id)
				if len(id) > maxRelationParamIDBytes {
					return nil, fmt.Errorf("%w: an id of %s is longer than %d bytes",
						errQueryParam, quoteParam(key), maxRelationParamIDBytes)
				}
				if id == "" || seen[id] {
					continue
				}
				count++
				if count > maxRelationParamIDs {
					return nil, fmt.Errorf("%w: the relation params name more than %d ids",
						errQueryParam, maxRelationParamIDs)
				}
				seen[id] = true
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			out[name] = ids
		}
	}
	return out, nil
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

// queryOfRead returns the query that query_id names in the expanded read of
// one type, and its name. The read of a query with several types names it as
// [dataentryconfig.Query.ConditionID] does, so such a query is refused where
// it was not expanded.
func queryOfRead(cfg *dataentryconfig.Config, typeName, id string) (string, dataentryconfig.Query, error) {
	q, ok := cfg.Queries[id]
	if ok && !q.IsMultiType() && q.EntityType == typeName {
		return id, q, nil
	}
	if name, t, split := dataentryconfig.SplitListConditionID(id); split && t == typeName {
		if multi := cfg.Queries[name]; multi.IsMultiType() && slices.Contains(multi.EntityTypes, t) {
			return name, multi, nil
		}
	}
	return "", q, fmt.Errorf("%w: unknown query %q for %s", errBadFilter, id, typeName)
}

// queryCondition resolves the condition of a query read of typeName: the
// query's `where:` and each mark the read switched on, all of which must hold.
func queryCondition(
	fn ViewConditionFunc, s *Schema, typeName string, query map[string][]string,
) (ViewConditionMatcher, error) {
	id, q, err := queryOfRead(s.Cfg, typeName, queryGet(query, queryIDParam))
	if err != nil {
		return nil, err
	}
	var lookup ViewConditionLookup
	if fn != nil {
		lookup, _ = fn(s.Cfg, s.Meta)
	}
	var parts []ViewConditionMatcher
	if q.Where != "" {
		key := q.ConditionID(id, typeName)
		m := viewConditionFor(lookup, viewKindQuery, key)
		if m == nil {
			return nil, fmt.Errorf("%s[%q]: %w", viewKindQuery, key, errViewConditionNotCompiled)
		}
		parts = append(parts, m)
	}
	for _, mark := range query[queryMarkParam] {
		if _, ok := q.Marks[mark]; !ok {
			return nil, fmt.Errorf("%w: unknown mark %q", errQueryParam, mark)
		}
		key := q.ConditionID(dataentryconfig.QueryMarkConditionID(id, mark), typeName)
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
	return allOf(parts), nil
}

// allOf returns a matcher that holds when every part holds. It offers a store
// form when each part does.
func allOf(parts []ViewConditionMatcher) ViewConditionMatcher {
	lowerers := make([]viewConditionLowerer, 0, len(parts))
	for _, p := range parts {
		l, ok := p.(viewConditionLowerer)
		if !ok {
			return allMatcher(parts)
		}
		lowerers = append(lowerers, l)
	}
	return allLowerer{allMatcher: parts, parts: lowerers}
}

// allLowerer is an [allMatcher] whose parts each offer a store form.
type allLowerer struct {
	allMatcher
	parts []viewConditionLowerer
}

// EntityType is the type every part was compiled against, or "" when they
// differ.
func (a allLowerer) EntityType() string {
	t := a.parts[0].EntityType()
	for _, p := range a.parts {
		if p.EntityType() != t {
			return ""
		}
	}
	return t
}

// EntityAttributes are the entity fields any part reads.
func (a allLowerer) EntityAttributes() []string {
	var out []string
	for _, p := range a.parts {
		out = append(out, p.EntityAttributes()...)
	}
	return out
}

// Lower ANDs the store forms of the parts. One part without a store form for
// this principal keeps the whole condition on the Go path.
func (a allLowerer) Lower(
	ctx context.Context, gate func(context.Context, string, acl.TraversalHop) (*store.RelationPredicate, error),
) (frag store.GraphQuery, empty, ok bool) {
	for _, p := range a.parts {
		f, none, lowered := p.Lower(ctx, gate)
		if !lowered {
			return frag, false, false
		}
		empty = empty || none
		frag.Props = append(frag.Props, f.Props...)
		frag.Related = append(frag.Related, f.Related...)
		frag.Where = store.AndWhere(frag.Where, f.Where)
	}
	return frag, empty, true
}

// allMatcher holds when every part holds.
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

// presentationList selects the source of computed groups and private order.
// The query alone selects rows. Never forward a presentation id as list_id,
// which would also select the list condition.
func presentationList(query map[string][]string) string {
	if queryGet(query, queryIDParam) != "" {
		return queryGet(query, presentationListParam)
	}
	return queryGet(query, listIDParam)
}
