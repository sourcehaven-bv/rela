package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// namedViewApp registers a ticket view and a component view and seeds one
// ticket.
func namedViewApp(t *testing.T) *App {
	t.Helper()
	app := newTestAppV1(t)
	views := app.State().Cfg.Views
	views["ticket_detail"] = ViewConfig{
		Title: "Ticket",
		Entry: ViewEntry{Type: "ticket"},
		Sections: []ViewSection{{Heading: "Just Title", Source: "entry", Display: "properties",
			Fields: []ViewSectionField{{Property: "title"}}}},
	}
	views["component_detail"] = ViewConfig{Title: "Component", Entry: ViewEntry{Type: "component"}}
	seedEntity(app, &entity.Entity{ID: "TKT-001", Type: "ticket",
		Properties: map[string]any{"title": "Test Ticket", "status": "open"}})
	return app
}

func namedViewGet(t *testing.T, app *App, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	app.views.handleV1Views(rec, req)
	return rec
}

// TestV1Views_NamedView pins `?view=`: it runs the named view, and refuses an
// unknown name, a view for another type and an empty or repeated parameter.
func TestV1Views_NamedView(t *testing.T) {
	app := namedViewApp(t)
	for _, tc := range []struct {
		name, query string
		status      int
		code        string
	}{
		{"absent keeps the type's view", "", http.StatusOK, ""},
		{"named view", "view=ticket_detail", http.StatusOK, ""},
		{"unknown", "view=nope", http.StatusNotFound, "view_not_found"},
		{"other type", "view=component_detail", http.StatusBadRequest, "view_type_mismatch"},
		{"empty", "view=", http.StatusBadRequest, "invalid_view"},
		{"repeated", "view=ticket_detail&view=ticket_detail", http.StatusBadRequest, "invalid_view"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/_views/ticket/TKT-001?"+tc.query, http.NoBody)
			rec := namedViewGet(t, app, req)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			if tc.code != "" {
				require.Contains(t, rec.Body.String(), "/errors/"+tc.code)
				return
			}
			var resp v1.ViewResponse
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
			require.Len(t, resp.Sections, 1)
			require.Equal(t, "Just Title", resp.Sections[0].Heading)
		})
	}
}

// TestV1Views_NamedViewErrorsNameTheView pins that the error says which view
// was asked for: view names are configuration, not secrets.
func TestV1Views_NamedViewErrorsNameTheView(t *testing.T) {
	app := namedViewApp(t)
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/_views/ticket/TKT-001?view="+url.QueryEscape("no such view"), http.NoBody)
	rec := namedViewGet(t, app, req)
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Contains(t, rec.Body.String(), "no such view")
}

// TestV1Views_NamedViewGatesEntry pins that a named view gates its entry like
// the default view, and that the view checks answer the same for a hidden,
// a missing and a visible id.
func TestV1Views_NamedViewGatesEntry(t *testing.T) {
	app := namedViewApp(t)
	seedEntity(app, &entity.Entity{ID: "TKT-002", Type: "ticket",
		Properties: map[string]any{"title": "secret ticket"}})
	d := mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"ticket"}}},
		Assignments: map[string]string{"alice": "viewer"},
	}, app.store)
	setTestACL(t, app, d)

	get := func(who, id, query string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/_views/ticket/"+id+"?"+query, http.NoBody)
		return namedViewGet(t, app, req.WithContext(gateCtxFor(principalCtx(who), t, d)))
	}
	require.Equal(t, http.StatusOK, get("alice", "TKT-002", "view=ticket_detail").Code)

	hidden := get("bob", "TKT-002", "view=ticket_detail")
	require.Equal(t, http.StatusNotFound, hidden.Code)
	require.Contains(t, hidden.Body.String(), "/errors/not_found")
	require.NotContains(t, hidden.Body.String(), "secret ticket")

	for query, code := range map[string]string{
		"view=nope": "view_not_found", "view=component_detail": "view_type_mismatch", "view=": "invalid_view",
	} {
		for _, id := range []string{"TKT-002", "TKT-404"} {
			for _, who := range []string{"alice", "bob"} {
				rec := get(who, id, query)
				require.Contains(t, rec.Body.String(), "/errors/"+code, who+" "+id+" "+query)
			}
		}
	}
}
