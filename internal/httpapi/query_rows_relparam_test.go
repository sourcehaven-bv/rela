package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// seedPeople adds the people of the relation param tests: Ann is assigned
// TASK-1 and ISS-1, a person staff may not read is assigned TASK-2, and Bob
// is assigned nothing but views ISS-2, over another relation.
func (a queryRowsApp) seedPeople() {
	for id, title := range map[string]string{"PER-1": "Ann", "PER-2": "Secret", "PER-3": "Bob"} {
		status := "public"
		if title == "Secret" {
			status = "private"
		}
		seedEntity(a.App, &entity.Entity{ID: id, Type: "person", Properties: map[string]any{
			"title": title, "status": status,
		}})
	}
	seedRelation(a.App, entity.NewRelation("PER-3", "viewer-of", "ISS-2"))
	for _, to := range []string{"TASK-1", "ISS-1"} {
		seedRelation(a.App, entity.NewRelation("PER-1", "assigned", to))
	}
	seedRelation(a.App, entity.NewRelation("PER-2", "assigned", "TASK-2"))
}

// relParamApp is a queryRowsApp with tasks, issues and people.
func relParamApp(t *testing.T, name string) queryRowsApp {
	t.Helper()
	app := newQueryRowsApp(t, queryRowsStores[name](t))
	app.seedTasks()
	app.seedIssues()
	app.seedPeople()
	return app
}

// relParamRoutes are the reads a relation param narrows: the rows route of a
// query with several types and with one, the typed read, and a grouped typed
// read. The typed read of all_task has no condition, so without a param the
// store selects its rows.
var relParamRoutes = []string{
	"_queries/all/rows?", "_queries/all_task/rows?", "tasks?query_id=all_task&",
	"tasks?query_id=work_task&group_by=status&",
}

// readRoute reads route with the params ps as user.
func (a queryRowsApp) readRoute(
	t *testing.T, user, route, ps string,
) (resp v1.ListResponse, body string, code int) {
	t.Helper()
	resp, rec := a.readRouteRec(t, user, route, ps)
	return resp, rec.Body.String(), rec.Code
}

// readRouteRec is readRoute with the whole answer.
func (a queryRowsApp) readRouteRec(
	t *testing.T, user, route, ps string,
) (v1.ListResponse, *httptest.ResponseRecorder) {
	t.Helper()
	rec := a.search(t, user, route+ps)
	var resp v1.ListResponse
	if rec.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp), rec.Body.String())
	}
	return resp, rec
}

// TestQueryParam_HiddenRelatedItemEqualsMissing pins that a relation param is
// no existence test: an id of a hidden item gives the same answer, body and
// headers, as a missing, malformed, wrongly typed or unrelated one, on every
// route. "Ann" and "Secret" are titles of people: a title matches nothing.
func TestQueryParam_HiddenRelatedItemEqualsMissing(t *testing.T) {
	ids := []string{
		"PER-2", "PER-404", "a/b", "PER-2@x", "PRJ-1", "TASK-2", "PER-3", "rowreader", "Secret", "Ann",
	}
	for name := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			app := relParamApp(t, name)
			for _, route := range relParamRoutes {
				type answer struct {
					body   string
					header http.Header
				}
				var answers []answer
				for _, id := range ids {
					resp, rec := app.readRouteRec(t, "staff", route, "p.who="+url.QueryEscape(id))
					require.Equal(t, http.StatusOK, rec.Code, "%s %s: %s", route, id, rec.Body)
					require.Zero(t, resp.Meta.Total, "%s %s", route, id)
					// The links repeat the request, so they name the id itself.
					header := rec.Header().Clone()
					header.Set("Link", strings.ReplaceAll(header.Get("Link"), url.QueryEscape(id), "ID"))
					answers = append(answers, answer{rec.Body.String(), header})
				}
				for i, a := range answers {
					require.Equal(t, answers[0], a, "%s: %s differs from %s", route, ids[i], ids[0])
				}
				resp, _, _ := app.readRoute(t, "admin", route, "p.who=PER-2")
				require.Equal(t, 1, resp.Meta.Total, "%s: the hidden person has a task", route)
			}
		})
	}
}

// TestQueryParam_RelationNarrowsEveryRoute pins that the param narrows every
// route to the rows linked to the item, and that ids that all miss keep no
// rows rather than none of the narrowing.
func TestQueryParam_RelationNarrowsEveryRoute(t *testing.T) {
	want := map[string][]string{
		"_queries/all/rows?":       {"ISS-1", "TASK-1"},
		"_queries/all_task/rows?":  {"TASK-1"},
		"tasks?query_id=all_task&": {"TASK-1"},
	}
	for name := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			app := relParamApp(t, name)
			for _, route := range relParamRoutes {
				all, _, _ := app.readRoute(t, "staff", route, "")
				require.Greater(t, all.Meta.Total, 2, route)
				resp, body, code := app.readRoute(t, "staff", route, "p.who=PER-1")
				require.Equal(t, http.StatusOK, code, body)
				if w, ok := want[route]; ok {
					require.ElementsMatch(t, w, rowIDs(resp), route)
					require.Equal(t, len(w), resp.Meta.Total, route)
				} else {
					require.Equal(t, 1, resp.Meta.Total, "%s: TASK-1 is the one open task of PER-1", route)
				}
				for _, miss := range []string{"PER-404", "PER-404,PER-2", "PER-3"} {
					resp, _, _ := app.readRoute(t, "staff", route, "p.who="+miss)
					require.Zero(t, resp.Meta.Total, "%s %s", route, miss)
				}
				same, _, _ := app.readRoute(t, "staff", route, "p.who=&p.who=%20")
				require.Equal(t, all.Meta.Total, same.Meta.Total, "%s: an empty param does not narrow", route)
			}
		})
	}
}

// TestQueryParam_RelationCountsReadableRowsOnly pins that the param narrows
// the gated read of each type and adds no row the reader may not read: a type
// without a read grant, and rows a `when:` hides. A param over the anchor's
// relation gives the same rows as the anchor, so it follows the anchor's
// rules for edges the reader cannot see.
func TestQueryParam_RelationCountsReadableRowsOnly(t *testing.T) {
	for name := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			app := relParamApp(t, name)
			got := app.rows(t, "personreader", "all", "p.who=PER-1")
			require.Equal(t, []string{"TASK-1"}, rowIDs(got), "issues are hidden")
			require.Equal(t, 1, got.Meta.Total)
			for _, user := range []string{"admin", "rowreader", "taskreader", "openreader", "staff"} {
				for _, id := range []string{"all", "all_task", "work"} {
					byAnchor := app.rows(t, user, id, "via=0&context=PRJ-1")
					byParam := app.rows(t, user, id, "p.proj=PRJ-1")
					require.Equal(t, rowIDs(byAnchor), rowIDs(byParam), "%s %s", user, id)
					require.Equal(t, byAnchor.Meta.Total, byParam.Meta.Total, "%s %s", user, id)
				}
			}
			require.Equal(t, []string{"ISS-2", "TASK-1"}, rowIDs(app.rows(t, "openreader", "all", "p.proj=PRJ-1")),
				"openreader reads open rows only")
		})
	}
}

// TestQueryParam_RelationAndAnchorIntersect pins how the narrowings combine:
// the ids of one param widen it, and every param and the anchor narrow.
func TestQueryParam_RelationAndAnchorIntersect(t *testing.T) {
	for name := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			app := relParamApp(t, name)
			for query, want := range map[string][]string{
				"p.who=PER-1&via=0&context=PRJ-1": {"ISS-1", "TASK-1"},
				"p.who=PER-1&via=0&context=PRJ-2": {},
				"p.who=PER-1&p.proj=PRJ-1":        {"ISS-1", "TASK-1"},
				"p.who=PER-1&p.proj=PRJ-2":        {},
				"p.who=PER-1,PER-2":               {"ISS-1", "TASK-1", "TASK-2"},
				"p.who=PER-1&p.who=PER-2":         {"ISS-1", "TASK-1", "TASK-2"},
				"p.who=PER-2&p.proj=PRJ-1,PRJ-2":  {"TASK-2"},
			} {
				got := app.rows(t, "admin", "all", query)
				require.ElementsMatch(t, want, rowIDs(got), query)
				require.Equal(t, len(want), got.Meta.Total, query)
			}
			// On a read of one type the order of the anchor's relation stays
			// for the rows the param keeps.
			byAnchor := app.rows(t, "admin", "plain_task", "via=0&context=PRJ-1")
			require.NotNil(t, byAnchor.Meta.RelationOrder)
			require.Len(t, byAnchor.Data, 3)
			got := app.rows(t, "admin", "plain_task", "via=0&context=PRJ-1&p.who=PER-1,PER-2")
			want := slices.DeleteFunc(rowIDs(byAnchor), func(id string) bool { return id == "TASK-3" })
			require.Equal(t, want, rowIDs(got))
			require.NotNil(t, got.Meta.RelationOrder)
		})
	}
}

// TestQueryParam_RelationLimits pins the limits of a relation param: they look
// at the request text only, so the ids here need not exist.
func TestQueryParam_RelationLimits(t *testing.T) {
	ids := func(n int) string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("PER-x%d", i)
		}
		return strings.Join(out, ",")
	}
	long := func(n int) string { return "P" + strings.Repeat("x", n-1) }
	app := relParamApp(t, "memory")
	for query, code := range map[string]int{
		"p.who=" + ids(20): http.StatusOK,
		"p.who=" + ids(21): http.StatusBadRequest,
		"p.who=" + ids(20) + ",PER-x0,%20PER-x1&p.who=PER-x2": http.StatusOK,
		"p.who=" + ids(10) + "&p.proj=" + ids(11):             http.StatusBadRequest,
		"p.who=" + ids(10) + "&p.proj=" + ids(10):             http.StatusOK,
		"p.who=" + long(maxRelationParamIDBytes):              http.StatusOK,
		"p.who=" + long(maxRelationParamIDBytes+1):            http.StatusBadRequest,
		"p.who=,%20,,PER-1":                                   http.StatusOK,
		"p.nope=PER-1":                                        http.StatusBadRequest,
		"filter%5Bassigned%5D=PER-1&p.who=PER-1":              http.StatusBadRequest,
	} {
		for _, route := range relParamRoutes[:3] {
			_, body, got := app.readRoute(t, "staff", route, query)
			if route == "tasks?query_id=all_task&" && strings.HasPrefix(query, "filter") {
				continue // the typed read refuses an undeclared key in its own way
			}
			require.Equal(t, code, got, "%s%s: %s", route, query, body)
			if code == http.StatusBadRequest {
				require.Contains(t, body, "invalid_query", "%s%s", route, query)
			}
		}
	}
}

// TestQueryParam_RelationNarrowsATabScope pins that the param narrows a typed
// read that a page tab scopes, like the anchor of a query.
func TestQueryParam_RelationNarrowsATabScope(t *testing.T) {
	app := relParamApp(t, "memory")
	installPagesConfig(app.App, map[string]dataentryconfig.List{"tasks": {EntityType: "task"}},
		map[string]dataentryconfig.Page{"proj": {
			PageHeader: dataentryconfig.PageHeader{Label: "Project", EntityType: "project"},
			Tabs: []dataentryconfig.PageTab{{ID: "tasks", Label: "Tasks", List: "tasks", Scope: &dataentryconfig.PageTabScope{
				Relation: "belongs", Direction: dataentryconfig.DirectionIncoming,
			}}},
		}}, nil)
	for ps, want := range map[string][]string{
		"anchor=PRJ-1":                   {"TASK-1", "TASK-2", "TASK-3"},
		"anchor=PRJ-1&p.who=PER-1":       {"TASK-1"},
		"anchor=PRJ-1&p.who=PER-1,PER-2": {"TASK-1", "TASK-2"},
		"anchor=PRJ-2&p.who=PER-1":       {},
		"anchor=PRJ-1&p.who=PER-404":     {},
	} {
		resp, body, code := app.readRoute(t, "admin", "tasks?query_id=all_task&scope_page=proj&scope_tab=tasks&", ps)
		require.Equal(t, http.StatusOK, code, "%s: %s", ps, body)
		require.ElementsMatch(t, want, rowIDs(resp), ps)
	}
}

// TestQueryParam_RelationNarrowsStoreRead pins that a read the store path
// serves without the param leaves that path when the param names ids, so
// the store does not return rows the param leaves out.
func TestQueryParam_RelationNarrowsStoreRead(t *testing.T) {
	counting := storetest.NewCounting(memstore.New())
	app := newQueryRowsApp(t, counting)
	app.seedTasks()
	app.seedPeople()
	const route = "tasks?query_id=all_task&"
	counting.Reset()
	all, _, _ := app.readRoute(t, "admin", route, "")
	require.Len(t, all.Data, 4)
	require.Positive(t, counting.Calls()["CountMatched"], "the store selects the rows: %s", counting)
	counting.Reset()
	resp, _, _ := app.readRoute(t, "admin", route, "p.who=PER-1")
	require.Equal(t, []string{"TASK-1"}, rowIDs(resp))
	require.Equal(t, 1, resp.Meta.Total)
	require.Zero(t, counting.Calls()["CountMatched"], "the param keeps the read off the store path: %s", counting)
}

// TestRelationParamIDs_StopsAtTheLimit pins that the scan of a value stops at
// the first id over a limit: an id after it, which would be refused too, is
// never reached, so the error names the first limit passed.
func TestRelationParamIDs_StopsAtTheLimit(t *testing.T) {
	q := dataentryconfig.Query{Params: map[string]dataentryconfig.QueryParam{
		"who": {Relation: "assigned", Direction: dataentryconfig.DirectionIncoming},
	}}
	ids := make([]string, maxRelationParamIDs+1)
	for i := range ids {
		ids[i] = fmt.Sprintf("P%d", i)
	}
	long := strings.Repeat("x", maxRelationParamIDBytes+1)
	tail := strings.Repeat(",y", 100_000)

	_, err := relationParamIDs(q, map[string][]string{"p.who": {strings.Join(ids, ",") + "," + long + tail}})
	require.ErrorIs(t, err, errQueryParam)
	require.Contains(t, err.Error(), "more than 20 ids")

	_, err = relationParamIDs(q, map[string][]string{"p.who": {"P1," + long + "," + strings.Join(ids, ",") + tail}})
	require.ErrorIs(t, err, errQueryParam)
	require.Contains(t, err.Error(), "longer than 256 bytes")

	got, err := relationParamIDs(q, map[string][]string{"p.who": {" P1 ,P1,, P2", "P2,P3"}, "p.other": {"P9"}})
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"who": {"P1", "P2", "P3"}}, got)
}
