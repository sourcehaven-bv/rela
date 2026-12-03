package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

type recordingUI struct{ host UIHost }

func (u *recordingUI) Mount(mux *http.ServeMux) {
	mux.HandleFunc("/static/", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "static") })
}

func (u *recordingUI) Root() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "shell") })
}

func (u *recordingUI) MountAPI(*http.ServeMux) {}

func (u *recordingUI) EditorBundle() (js, css []byte) { return []byte("js"), []byte("css") }

// TestRouter_UIOption pins the UI seam: without WithUI the router is API-only
// and `/` is the headless pointer; with it, the UI's mounts and root are
// served on the outer mux, `/` keeps the OpenAPI Link header, and the editor
// bundle reaches the apps handler.
func TestRouter_UIOption(t *testing.T) {
	get := func(h http.Handler, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))
		return rec
	}

	t.Run("no UI", func(t *testing.T) {
		router := newTestAppV1(t).NewRouter()
		if rec := get(router, "/"); rec.Body.String() != headlessRootBody {
			t.Errorf("GET / = %d %q, want the headless pointer", rec.Code, rec.Body.String())
		}
		for _, p := range []string{"/static/favicon.svg", "/_custom/custom.css", "/tickets/TKT-1"} {
			if rec := get(router, p); rec.Code != http.StatusNotFound {
				t.Errorf("GET %s = %d, want 404", p, rec.Code)
			}
		}
	})

	t.Run("with UI", func(t *testing.T) {
		app := newTestAppV1(t)
		ui := &recordingUI{}
		router := app.NewRouter(WithUI(func(h UIHost) UI { ui.host = h; return ui }))
		if ui.host.Files == nil || ui.host.State == nil || ui.host.State().Config.App().Name != app.Cfg().App.Name || ui.host.InternalError == nil || len(ui.host.Routes) != 7 {
			t.Fatalf("UIHost = %+v, want the app's files, state and routes", ui.host)
		}
		rec := get(router, "/")
		if rec.Body.String() != "shell" {
			t.Errorf("GET / = %q, want the UI root", rec.Body.String())
		}
		if rec.Header().Get("Link") == "" {
			t.Error("GET / lost the OpenAPI Link header")
		}
		if got := get(router, "/tickets/TKT-1").Body.String(); got != "shell" {
			t.Errorf("GET /tickets/TKT-1 = %q, want the UI root", got)
		}
		if got := get(router, "/static/x").Body.String(); got != "static" {
			t.Errorf("GET /static/x = %q, want the UI mount", got)
		}
		if ed := app.editor.Load(); string(ed.js) != "js" || string(ed.css) != "css" || ed.jsETag == "" {
			t.Errorf("editor bundle = %+v, want the UI's", ed)
		}
	})
}

// probeUI mounts one API route that reports what the ACL lets its caller
// read.
type probeUI struct{ recordingUI }

func (*probeUI) MountAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/_probe", func(w http.ResponseWriter, r *http.Request) {
		gate := readGateFromContext(r.Context())
		tkt, _ := gate.PermitsRead(r.Context(), "ticket", "TKT-001")
		doc, _ := gate.PermitsRead(r.Context(), "document", "DOC-001")
		_, _ = fmt.Fprintf(w, "ticket=%t document=%t", tkt, doc)
	})
}

// TestRouter_UIAPIRouteRunsBehindACL pins that a route the UI mounts with
// MountAPI runs behind identity binding and the ACL request, like every
// /api/ route, so a UI handler cannot read past the caller's grants.
func TestRouter_UIAPIRouteRunsBehindACL(t *testing.T) {
	app := newTestAppV1(t)
	seedEntity(app, &entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "t"}})
	seedEntity(app, &entity.Entity{ID: "DOC-001", Type: "document", Properties: map[string]any{"title": "d"}})
	setTestACL(t, app, mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"ticket"}}},
		Assignments: map[string]string{"alice": "viewer"},
	}, app.store))
	app.SetPrincipalResolver(func(*http.Request) principal.Principal {
		return principal.Principal{User: "alice", Tool: principal.ToolDataEntry}
	})
	router := app.NewRouter(WithUI(func(UIHost) UI { return &probeUI{} }))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/_probe", http.NoBody))
	if got := rec.Body.String(); got != "ticket=true document=false" {
		t.Errorf("UI API route saw %q, want alice's grants: ticket=true document=false", got)
	}
}

// TestRouter_NilUIBuilderIsHeadless pins that WithUI(nil), what a headless
// build's dataentry.Builder returns, serves no UI.
func TestRouter_NilUIBuilderIsHeadless(t *testing.T) {
	app := newTestAppV1(t)
	rec := httptest.NewRecorder()
	app.NewRouter(WithUI(nil)).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/x", http.NoBody))
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /static/x with a nil UI = %d, want 404", rec.Code)
	}
}

// refusalUI mounts one API route that records whether it ran.
type refusalUI struct {
	recordingUI
	called *bool
}

func (u *refusalUI) MountAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/_probe", func(http.ResponseWriter, *http.Request) { *u.called = true })
}

// TestRouter_UIAPIRouteRefusedWithoutIdentity pins that a route the UI mounts
// with MountAPI is refused as unauthenticated when no principal is named, and
// its handler never runs.
func TestRouter_UIAPIRouteRefusedWithoutIdentity(t *testing.T) {
	app := newTestAppV1(t)
	setTestACL(t, app, mustNewACL(t, &acl.Policy{}, app.store))
	app.SetPrincipalResolver(func(*http.Request) principal.Principal {
		return principal.Principal{Tool: principal.ToolDataEntry}
	})
	called := false
	router := app.NewRouter(WithUI(func(UIHost) UI { return &refusalUI{called: &called} }))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/_probe", http.NoBody))
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "unauthenticated") {
		t.Errorf("UI API route without identity = %d %s, want 401 unauthenticated", rec.Code, rec.Body)
	}
	if called {
		t.Error("the UI handler ran without an identity")
	}
}
