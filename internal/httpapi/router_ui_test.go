package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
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
		if ui.host.Files == nil || ui.host.State == nil || ui.host.State().Cfg != app.Cfg() || len(ui.host.Routes) != 7 {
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
