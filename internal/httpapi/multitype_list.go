package httpapi

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/filter"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// listRowsPrefix is the route of a list's rows, read by list id rather than
// by entity type: GET /api/v1/_lists/{id}/rows. It serves a list with
// several entity_types (TKT-R639IM3); a list with one type delegates to
// the type-keyed read.
const listRowsPrefix = "/api/v1/_lists/"

// maxMultiTypeWindow caps offset+limit on a list with several types. Each
// type reads that many rows before the merge, so the cap bounds one
// request at types × maxMultiTypeWindow rows.
const maxMultiTypeWindow = 10000

// multiTypeListParams are the query keys the rows of a list with several
// types accept, beside `filter[...]`. Any other key is refused, so a
// single-type option is never silently applied to one type only.
var multiTypeListParams = map[string]bool{
	"page": true, "per_page": true, "sort": true, "q": true, "fields": true,
	QueryScopeParam: true, WorldParam: true,
}

// multiTypeQueryError checks the query of a list with several types: only
// the allowed keys, and filters and sort keys on properties every row type
// declares alike.
func multiTypeQueryError(state *Schema, list dataentryconfig.List, query url.Values) error {
	for _, key := range slices.Sorted(maps.Keys(query)) {
		if !multiTypeListParams[key] && !strings.HasPrefix(key, "filter[") {
			return fmt.Errorf("%w: %q is not supported on a list with several entity_types", errBadFilter, key)
		}
	}
	for _, ref := range listQueryProperties(query, nil) {
		if !entityPkg.IsEntityPropertyKey(ref.property) || filter.IsVirtualSortProperty(ref.property) {
			continue
		}
		if !list.SharesProperty(state.Meta, ref.property) {
			return fmt.Errorf("%w: cannot %s on %q: the list's entity_types do not all declare it alike",
				errBadFilter, ref.use, ref.property)
		}
	}
	return nil
}

// multiTypeRead selects the rows of a read over several entity types. Every
// type must declare the properties query sorts and filters on alike; the
// caller checks that, as [multiTypeQueryError] does for a list.
type multiTypeRead struct {
	types []string
	// query holds the request values all types share, the sort among them.
	query url.Values
	// setType adds the values of one type to its own copy of query. It must
	// leave the sort alone, because the rows merge in one order.
	setType func(entityType string, query url.Values)
	// reach narrows the rows of every type, as [gatedListQuery] does.
	//
	// Nil: accepted. The read is not narrowed.
	reach map[string]bool
	// budget limits the rows all types together read in Go.
	//
	// Nil: accepted. The number of rows is not limited.
	budget *rowBudget
	// window caps page*perPage.
	//
	// Zero: accepted. The cap is [maxMultiTypeWindow].
	window int
}

// listRowsRead is the read of a list with several entity_types: query for
// each type, with the list's condition compiled for that type.
func listRowsRead(listID string, list dataentryconfig.List, query url.Values) multiTypeRead {
	return multiTypeRead{
		types: list.EntityTypes,
		query: query,
		setType: func(entityType string, query url.Values) {
			query.Set(listIDParam, dataentryconfig.ListConditionID(listID, entityType))
		},
	}
}

// multiTypeListPage reads one page of rows of several entity types. Each
// type runs the single-type pipeline for the first page*perPage rows, under
// its own read gate, field gate, scope and condition. The rows merge in one
// order, ties broken by id; without a sort the order is by id. The total
// sums the gated per-type totals. A text search runs once for all types.
func (p *listPipeline) multiTypeListPage(
	ctx context.Context, state *Schema, read multiTypeRead, page, perPage int,
) ([]*entityPkg.Entity, int, error) {
	deepest := cmp.Or(read.window, maxMultiTypeWindow)
	if page < 1 || perPage < 1 || page > deepest/perPage {
		return nil, 0, fmt.Errorf("%w for a read of several entity_types: page %d of %d rows exceeds %d rows",
			errPageTooDeep, page, perPage, deepest)
	}
	window := page * perPage
	query := maps.Clone(read.query)
	if len(parseSortParam(query)) == 0 {
		query.Set("sort", idSortKey)
	}
	bounds := listBounds{
		conditions: compileOnce(p.conditions()), reach: read.reach, budget: read.budget,
		texts: p.queries().sharedTextSearch(ctx, queryGet(query, "q"), read.types),
	}
	var merged []*entityPkg.Entity
	total := 0
	for _, t := range read.types {
		typeQuery := maps.Clone(query)
		read.setType(t, typeQuery)
		rows, n, _, err := p.listPageIn(ctx, state, t, typeQuery, bounds, 1, window)
		if err != nil {
			return nil, 0, err
		}
		merged = append(merged, rows...)
		total += n
	}
	specs := parseSortParam(query)
	filter.QuerySortApply(newEntityQuerySort(specs, merged, state.Meta), merged, entityRecord, specs)
	start := min((page-1)*perPage, len(merged))
	end := min(start+perPage, len(merged))
	return merged[start:end], total, nil
}

// handleV1ListRows serves GET /api/v1/_lists/{id}/rows. An unknown list is
// a 404: list ids are config, which is not secret.
func (h *entityReadHandler) handleV1ListRows(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "")
		return
	}
	id, ok := rowsRouteID(r.URL.Path, listRowsPrefix)
	state := h.schema()
	list, found := state.Cfg.Lists[id]
	if !ok || !found {
		writeV1Error(w, r, http.StatusNotFound, "not_found", "Resource not found", "")
		return
	}
	query, err := strictQuery(r.URL)
	if err != nil {
		writeNamedQueryError(w, r, err)
		return
	}
	link := listLink{path: rowsRoute(listRowsPrefix, id), query: query}
	if !list.IsMultiType() {
		h.serveOneTypeRows(w, r, state, list.EntityType, listIDParam, id, link)
		return
	}
	if err = multiTypeQueryError(state, list, query); err != nil {
		writeListPipelineError(w, r, err)
		return
	}
	page, perPage, err := parseV1Pagination(query)
	if err != nil {
		writeListPipelineError(w, r, err)
		return
	}
	rows, total, err := h.lists().multiTypeListPage(r.Context(), state, listRowsRead(id, list, query), page, perPage)
	if err != nil {
		writeListPipelineError(w, r, err)
		return
	}
	data, err := h.wireListRows(r.Context(), state, ownPlural(state.Meta), query, false, rows)
	if err != nil {
		writeGateError(w, r, err)
		return
	}
	setListHeaders(w, link, page, perPage, total, total)
	writeV1JSON(w, http.StatusOK, v1.ListResponse{
		Data:    data,
		Meta:    v1.ListMeta{Total: total, Page: page, PerPage: perPage, HasMore: (page-1)*perPage+len(rows) < total},
		Actions: h.multiTypeCreateActions(r.Context(), list),
	})
}

// serveOneTypeRows answers a rows route whose list or query has one type,
// through the type-keyed read. param is the request parameter that names the
// list or query there; the links leave it out.
func (h *entityReadHandler) serveOneTypeRows(
	w http.ResponseWriter, r *http.Request, state *Schema, entityType, param, id string, link listLink,
) {
	query := maps.Clone(link.query)
	query.Set(param, id)
	h.serveTypeRows(w, r, entityType, pluralOf(state.Meta)(entityType), query, link)
}

// multiTypeCreateActions offers `create:<type>` for each type of the list's
// create_forms the principal may create. The write endpoint authorizes the
// create again; this only decides which menu entries to show.
func (h *entityReadHandler) multiTypeCreateActions(ctx context.Context, list dataentryconfig.List) map[string]bool {
	out := make(map[string]bool, len(list.CreateForms))
	aff := h.affordances()
	for _, t := range slices.Sorted(maps.Keys(list.CreateForms)) {
		out["create:"+t] = aff.computeCollectionActions(ctx, t)["create"]
	}
	return out
}

// rowsRoute is the rows route of id under prefix.
func rowsRoute(prefix, id string) string { return prefix + id + "/rows" }

// rowsRouteID returns the id of a [rowsRoute] path under prefix, and false for
// any other shape.
func rowsRouteID(path, prefix string) (string, bool) {
	rest, ok := strings.CutPrefix(path, prefix)
	if !ok {
		return "", false
	}
	id, ok := strings.CutSuffix(rest, "/rows")
	if !ok || id == "" || strings.Contains(id, "/") {
		return "", false
	}
	return id, true
}
