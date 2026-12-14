package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// installTicketQuery publishes one query over tickets: not done, with a
// mark, a status param and the feature a ticket implements as anchor.
func installTicketQuery(t *testing.T, app *App) {
	t.Helper()
	next := *app.State()
	cfg := *next.Cfg
	cfg.Queries = map[string]dataentryconfig.Query{"open": {
		EntityType: "ticket",
		Where:      "entity.status ~= 'done'",
		Marks:      map[string]string{"first": "entity.title == 'TKT-001'"},
		Params: map[string]dataentryconfig.QueryParam{
			"status": {Property: "status"},
			"first":  {Mark: "first"},
		},
		Facets: []string{"status"},
		Anchors: []dataentryconfig.QueryAnchor{
			{Relation: "implements", Direction: dataentryconfig.DirectionOutgoing},
		},
	}}
	next.Cfg = &cfg
	app.schema.Publish(&next)
	wireRealViewConditions(t, app)
}

func viewerACL(t *testing.T, app *App, types ...string) *acl.Declarative {
	t.Helper()
	d := mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: types}},
		Assignments: map[string]string{"alice": "viewer"},
	}, app.store)
	setTestACL(t, app, d)
	return d
}

func TestNamedQuery_SelectsUnderACL(t *testing.T) {
	app := newTestAppV1(t)
	seedPageScopeGraph(app)
	installTicketQuery(t, app)
	d := viewerACL(t, app, "ticket", "feature")

	for query, want := range map[string][]string{
		"query_id=open":                            {"TKT-001", "TKT-003", "TKT-004", "TKT-005"},
		"query_id=open&p.first=true":               {"TKT-001"},
		"query_id=open&p.status=done":              {},
		"query_id=open&via=0&context=FEAT-1":       {"TKT-001", "TKT-003"},
		"query_id=open&via=0&context=FEAT-2&q=TKT": {"TKT-004"},
	} {
		resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", query)
		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", query, rec.Body)
		require.Equal(t, want, scopedIDs(resp), query)
		require.Equal(t, len(want), resp.Meta.Total, query)
	}
}

// A query read narrows what the ACL shows; it never adds a row to it.
func TestNamedQuery_NeverWidens(t *testing.T) {
	app := newTestAppV1(t)
	seedPageScopeGraph(app)
	installTicketQuery(t, app)
	seedEntity(app, &entity.Entity{ID: "alice", Type: "person", Properties: map[string]any{"title": "Alice"}})
	seedEntity(app, &entity.Entity{ID: "PRJ-1", Type: "project", Properties: map[string]any{"title": "Granted"}})
	seedRelation(app, entity.NewRelation("alice", "editor-of", "PRJ-1"))
	seedRelation(app, entity.NewRelation("TKT-001", "belongs-to", "PRJ-1"))
	seedRelation(app, entity.NewRelation("FEAT-1", "belongs-to", "PRJ-1"))
	d := mustNewACL(t, &acl.Policy{
		Roles:               map[string]acl.RoleDef{"editor": {Read: []string{"ticket", "feature"}}},
		RoleRelations:       map[string]acl.RoleRelationDef{"editor-of": {Confers: "editor"}},
		InheritRolesThrough: []string{"belongs-to"},
	}, app.store)
	setTestACL(t, app, d)

	for _, query := range []string{"query_id=open", "query_id=open&via=0&context=FEAT-1"} {
		resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", query)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, []string{"TKT-001"}, scopedIDs(resp), query)
		require.Equal(t, 1, resp.Meta.Total, query)
	}
}

// A hidden context, a missing one and one of another type answer alike.
func TestNamedQuery_HiddenContextIsIndistinguishable(t *testing.T) {
	app := newTestAppV1(t)
	seedPageScopeGraph(app)
	installTicketQuery(t, app)
	d := viewerACL(t, app, "ticket")

	bodies := map[string]string{}
	for _, id := range []string{"FEAT-1", "FEAT-NOPE", "TKT-001"} {
		_, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", "query_id=open&via=0&context="+id)
		require.Equal(t, http.StatusNotFound, rec.Code, "context %s: %s", id, rec.Body)
		bodies[id] = rec.Body.String()
	}
	require.Equal(t, bodies["FEAT-NOPE"], bodies["FEAT-1"], "hidden and missing contexts differ")
	require.Equal(t, bodies["FEAT-NOPE"], bodies["TKT-001"], "wrong-type and missing contexts differ")
}

// serveAsAlice serves GET /api/v1/<path> through the router as alice, under
// app's real policy.
func serveAsAlice(t *testing.T, app *App, path string) *httptest.ResponseRecorder {
	t.Helper()
	app.SetPrincipalResolver(func(*http.Request) principal.Principal {
		return principal.Principal{User: "alice", Tool: principal.ToolDataEntry}
	})
	rec := httptest.NewRecorder()
	app.NewRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/"+path, http.NoBody))
	return rec
}

// A param or facet over a property hidden from the reader is refused, and
// the query's condition sees the redacted row.
func TestNamedQuery_HiddenPropertyThroughRouter(t *testing.T) {
	app, _ := buildFieldPolicyApp(t, `
roles:
  viewer:
    read: [ticket]
    visible:
      ticket:
        - field: title
assignments:
  alice: viewer
`)
	seedPageScopeGraph(app)
	installTicketQuery(t, app)

	for _, query := range []string{"p.status=open", "p.status=open&p.status=done", "group_by=status", "sort=status"} {
		rec := serveAsAlice(t, app, "tickets?query_id=open&"+query)
		require.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", query, rec.Body)
	}
	// TKT-002 is done. The reader may not see that, so it stays.
	rec := serveAsAlice(t, app, "tickets?query_id=open")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, idsFromListBody(t, rec), 5)
	require.NotContains(t, rec.Body.String(), `"done"`)
}

func TestNamedQuery_ThroughRouterUnderACL(t *testing.T) {
	app, _ := buildFieldPolicyApp(t, `
roles:
  viewer:
    read: [ticket]
assignments:
  alice: viewer
`)
	seedPageScopeGraph(app)
	installTicketQuery(t, app)

	for path, want := range map[string]int{
		"tickets?query_id=open":                                         http.StatusOK,
		"tickets?query_id=nope":                                         http.StatusNotFound,
		"features?query_id=open":                                        http.StatusNotFound,
		"tickets?query_id=open&via=0&context=FEAT-1":                    http.StatusNotFound,
		"tickets?query_id=open&via=0&context=FEAT-NOPE":                 http.StatusNotFound,
		"tickets?query_id=open&filter%5Btitle%5D=x":                     http.StatusBadRequest,
		"tickets?query_id=open&list_id=x":                               http.StatusBadRequest,
		"tickets?query_id=open&query_scope=all":                         http.StatusBadRequest,
		"tickets?query_id=open&query_mark=first":                        http.StatusBadRequest,
		"tickets?query_id=open&p.first=true&p.first=false":              http.StatusBadRequest,
		"tickets?query_id=open&p.first=true%E2%80%A8":                   http.StatusBadRequest,
		"tickets?query_id=open&p.%00=x":                                 http.StatusBadRequest,
		"tickets?query_id=open&via=-1&context=FEAT-1":                   http.StatusBadRequest,
		"tickets?query_id=open&via=99999999999999999999&context=FEAT-1": http.StatusBadRequest,
		"tickets?query_id=open&sort=secret%0A":                          http.StatusBadRequest,
		"tickets?query_id=open&group_by=title":                          http.StatusBadRequest,
		"tickets?query_id=":                                             http.StatusBadRequest,
		"tickets?query_id=&query_id=open":                               http.StatusBadRequest,
		"tickets?query_id=open&query_id=other":                          http.StatusBadRequest,
	} {
		rec := serveAsAlice(t, app, path)
		require.Equal(t, want, rec.Code, "%s: %s", path, rec.Body)
	}
}

func TestCheckRenamedEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	require.Error(t, CheckRenamedEnv(env(map[string]string{"RELA_DATAENTRY_USER": "jv"})))
	require.NoError(t, CheckRenamedEnv(env(map[string]string{"RELA_DATAENTRY_USER": "jv", "RELA_DEV_USER": "jv"})))
	require.NoError(t, CheckRenamedEnv(env(nil)))
}
