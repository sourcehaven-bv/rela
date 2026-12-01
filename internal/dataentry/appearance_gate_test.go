package dataentry

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/rootfs"
)

// TestAppearanceWrites_RefusedWithoutPermission pins that every write route
// answers 403 and saves nothing when the host does not permit the edit.
func TestAppearanceWrites_RefusedWithoutPermission(t *testing.T) {
	cases := []struct {
		name string
		call func(app *testApp) *httptest.ResponseRecorder
	}{
		{"save settings", func(app *testApp) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPut, "/api/v1/_settings", strings.NewReader(`{"defaults":{}}`))
			app.appearance.handleAPISettingsCRUD(w, r)
			return w
		}},
		{"save palette", func(app *testApp) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPut, "/api/v1/_palette", strings.NewReader(`{"accent":"#e11d48"}`))
			app.appearance.handleAPIPaletteCRUD(w, r)
			return w
		}},
		{"upload logo", func(app *testApp) *httptest.ResponseRecorder {
			return uploadLogo(t, app, "logo", makeTinyPNG(t))
		}},
		{"delete logo", func(app *testApp) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			app.appearance.handleAPIThemeLogo(w, httptest.NewRequest(http.MethodDelete, "/api/v1/_theme/logo", http.NoBody))
			return w
		}},
		{"import theme", func(app *testApp) *httptest.ResponseRecorder {
			return uploadThemePackage(t, app, "file", []byte("not a zip"))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := newHandlerTestApp(t)
			app.permits = false
			w := tc.call(app)
			if w.Code != http.StatusForbidden {
				t.Errorf("status = %d, want 403: %s", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), acl.PermSettingsEdit) {
				t.Errorf("403 body does not name %s: %s", acl.PermSettingsEdit, w.Body.String())
			}
			if app.saves != 0 {
				t.Errorf("saves = %d, want 0", app.saves)
			}
		})
	}
}

// TestUI_MountAPIRoutes pins the API routes MountAPI serves, including the
// host's routes, and that Mount registers nothing under /api/.
func TestUI_MountAPIRoutes(t *testing.T) {
	h := testHost(t, rootfs.New(t.TempDir()), &httpapi.Config{})
	hostRoutes := []string{"/api/v1/_sidebar", "/api/v1/_dashboard/card"}
	for _, p := range hostRoutes {
		h.Routes = append(h.Routes, httpapi.APIRoute{Pattern: p, Handler: http.NotFoundHandler()})
	}
	ui, err := newUI(h, fstest.MapFS{}, fstest.MapFS{"index.html": {Data: []byte(testSPAShell)}})
	if err != nil {
		t.Fatal(err)
	}

	api := http.NewServeMux()
	ui.MountAPI(api)
	want := append([]string{
		"/api/v1/_config", "/api/v1/_settings", "/api/v1/_palette", "/api/v1/_theme/logo",
		"/api/v1/_theme/export", "/api/v1/_theme/import",
	}, hostRoutes...)
	for _, p := range want {
		if _, pattern := api.Handler(httptest.NewRequest(http.MethodGet, p, http.NoBody)); pattern != p {
			t.Errorf("MountAPI: %s matched %q", p, pattern)
		}
	}

	outer := http.NewServeMux()
	ui.Mount(outer)
	if _, pattern := outer.Handler(httptest.NewRequest(http.MethodGet, "/api/v1/_settings", http.NoBody)); pattern != "" {
		t.Errorf("Mount registered %q under /api/", pattern)
	}
}

// TestAppearanceWrites_SaveErrors pins how a save that fails after the
// handler's own check is answered: a refusal by the host is a 403, any other
// failure a 500 that does not leak the cause.
func TestAppearanceWrites_SaveErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want int
	}{
		{"host refuses", httpapi.ErrSettingsEditForbidden, http.StatusForbidden},
		{"store fails", errors.New("disk on fire"), http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, call := range []func(app *testApp) *httptest.ResponseRecorder{
				func(app *testApp) *httptest.ResponseRecorder {
					w := httptest.NewRecorder()
					r := httptest.NewRequest(http.MethodPut, "/api/v1/_settings", strings.NewReader(`{"defaults":{}}`))
					app.appearance.handleAPISettingsCRUD(w, r)
					return w
				},
				func(app *testApp) *httptest.ResponseRecorder {
					w := httptest.NewRecorder()
					app.appearance.handleAPIThemeLogo(w, httptest.NewRequest(http.MethodDelete, "/api/v1/_theme/logo", http.NoBody))
					return w
				},
			} {
				app := newHandlerTestApp(t)
				app.saveErr = tc.err
				w := call(app)
				if w.Code != tc.want {
					t.Errorf("status = %d, want %d: %s", w.Code, tc.want, w.Body.String())
				}
				if strings.Contains(w.Body.String(), "disk on fire") {
					t.Errorf("response leaks the cause: %s", w.Body.String())
				}
			}
		})
	}
}

// TestSaveSettings_Persists pins a permitted save of the create-form
// defaults and the refusal of a malformed body.
func TestSaveSettings_Persists(t *testing.T) {
	app := newHandlerTestApp(t)
	body := `{"defaults":{"status":"open"},"overrides":[{"types":["ticket"],"defaults":{"status":"closed"}}]}`
	w := httptest.NewRecorder()
	app.appearance.handleAPISettingsCRUD(w, httptest.NewRequest(http.MethodPost, "/api/v1/_settings", strings.NewReader(body)))
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	if app.defaults == nil || app.defaults.Defaults["status"] != "open" || len(app.defaults.Overrides) != 1 {
		t.Errorf("saved defaults = %+v", app.defaults)
	}

	w = httptest.NewRecorder()
	app.appearance.handleAPISettingsCRUD(w, httptest.NewRequest(http.MethodPut, "/api/v1/_settings", strings.NewReader("{")))
	if w.Code != http.StatusBadRequest {
		t.Errorf("malformed body: %d, want 400", w.Code)
	}
}
