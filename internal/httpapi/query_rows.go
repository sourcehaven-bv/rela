package httpapi

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// queryRowsPrefix is the route of a named query's rows:
// GET /api/v1/_queries/{id}/rows. It serves every query, also one with
// several entity_types, whose rows it returns as one ordered list
// (TKT-6N63RJ1). A query with one type delegates to the type-keyed read.
const queryRowsPrefix = "/api/v1/_queries/"

const (
	// maxQueryWindow caps page × per_page × types of a query with several
	// types: the rows the per-type reads return before the merge.
	maxQueryWindow = 10000
	// maxQueryJudged caps the rows a query with several types reads to judge
	// them in Go, all types together.
	maxQueryJudged = 20000
	// maxQueryIncludeDepth caps the relations in one path of `include`.
	maxQueryIncludeDepth = 3
	// maxQuerySearchLength caps the characters of `q`.
	maxQuerySearchLength = 1000
)

// queryRowsParams are the request parameters of the query rows route, beside
// the params the query declares (p.<param>).
var queryRowsParams = map[string]bool{
	"page": true, "per_page": true, "sort": true, "q": true, WorldParam: true, AsOfParam: true,
	anchorParam: true, contextParam: true, "include": true, "field_verdicts": true, "comment_counts": true,
}

// queryRowsParamError checks the request parameters of the query rows route.
func queryRowsParamError(query url.Values) error {
	for _, key := range slices.Sorted(maps.Keys(query)) {
		if !queryRowsParams[key] && !strings.HasPrefix(key, queryParamPfx) {
			return fmt.Errorf("%w: %s is not supported here", errQueryParam, quoteParam(key))
		}
	}
	for _, include := range query["include"] {
		for path := range strings.SplitSeq(include, ",") {
			if strings.Count(path, ".") >= maxQueryIncludeDepth {
				return fmt.Errorf("%w: include %s is more than %d relations deep",
					errQueryParam, quoteParam(path), maxQueryIncludeDepth)
			}
		}
	}
	if utf8.RuneCountInString(query.Get("q")) > maxQuerySearchLength {
		return fmt.Errorf("%w: q has more than %d characters", errQueryParam, maxQuerySearchLength)
	}
	if query.Has("q") && query.Has(AsOfParam) {
		return fmt.Errorf("%w: give q or %s, not both", errQueryParam, AsOfParam)
	}
	return nil
}

// handleV1QueryRows serves GET /api/v1/_queries/{id}/rows. An unknown query
// is a 404: query names are config, which is not secret.
func (h *entityReadHandler) handleV1QueryRows(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "")
		return
	}
	id, ok := rowsRouteID(r.URL.Path, queryRowsPrefix)
	state := h.schema()
	q, found := state.Cfg.Queries[id]
	if !ok || !found {
		writeV1Error(w, r, http.StatusNotFound, "not_found", "Resource not found", "")
		return
	}
	query, err := strictQuery(r.URL)
	if err == nil {
		err = queryRowsParamError(query)
	}
	if err != nil {
		writeNamedQueryError(w, r, err)
		return
	}
	link := listLink{path: rowsRoute(queryRowsPrefix, id), query: query}
	if q.IsMultiType() {
		h.serveMultiTypeQueryRows(w, r, state, id, q, link)
		return
	}
	h.serveOneTypeRows(w, r, state, q.EntityType, queryIDParam, id, link)
}

// serveMultiTypeQueryRows serves the rows of a query with several types. The
// context of an anchor is read once, and its related ids narrow the read of
// each type.
func (h *entityReadHandler) serveMultiTypeQueryRows(
	w http.ResponseWriter, r *http.Request, state *Schema, id string, q dataentryconfig.Query, link listLink,
) {
	ctx, asked := r.Context(), link.query
	query, err := expandQuery(id, q, asked, q.SharesProperty(state.Meta, "title"))
	if err != nil {
		writeNamedQueryError(w, r, err)
		return
	}
	sortIgnored := replaceHiddenSort(ctx, h.fields(), q.EntityTypes, asked, query)
	reach, err := h.queryReach(ctx, state.Meta, q, query)
	if err != nil {
		writeListPipelineError(w, r, err)
		return
	}
	byParams, err := h.queryParamReach(ctx, state.Meta, q, asked)
	if err != nil {
		writeListPipelineError(w, r, err)
		return
	}
	reach = intersectReach(reach, byParams)
	query.Del(anchorParam)
	query.Del(contextParam)

	page, perPage, err := parseV1Pagination(query)
	if err != nil {
		writeListPipelineError(w, r, err)
		return
	}
	read := queryRowsRead(id, q, query, reach)
	rows, total, err := h.lists().multiTypeListPage(ctx, state, read, page, perPage)
	if err != nil {
		writeListPipelineError(w, r, err)
		return
	}
	data, err := h.wireListRows(ctx, state, ownPlural(state.Meta), query, false, rows)
	if err != nil {
		writeGateError(w, r, err)
		return
	}
	var included map[string]v1.Entity
	if include := query.Get("include"); include != "" {
		included = h.resolveV1Includes(ctx, rows, include)
	}
	if !h.rowExtras(w, r, query, rows, data) {
		return
	}
	reachable := read.reachable(total, perPage)
	setListHeaders(w, link, page, perPage, reachable, total)
	writeListResponse(w, v1.ListResponse{
		Data: data,
		Meta: v1.ListMeta{
			Total: total, Page: page, PerPage: perPage, HasMore: page*perPage < reachable, SortIgnored: sortIgnored,
		},
	}, included)
}

// reachable is how many of total rows the pages of the read can reach: the
// rows up to the deepest page its window allows.
func (m multiTypeRead) reachable(total, perPage int) int {
	return min(total, m.window/perPage*perPage)
}

// queryRowsRead is the read of query q with several entity_types, named id:
// query for each type, with the query's conditions compiled for that type.
func queryRowsRead(id string, q dataentryconfig.Query, query url.Values, reach map[string]bool) multiTypeRead {
	return multiTypeRead{
		types: q.EntityTypes,
		query: query,
		setType: func(entityType string, query url.Values) {
			query.Set(queryIDParam, q.ConditionID(id, entityType))
		},
		reach:  reach,
		budget: newRowBudget(maxQueryJudged),
		window: maxQueryWindow / len(q.EntityTypes),
	}
}
