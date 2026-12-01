package dataentry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	v1 "github.com/Sourcehaven-BV/rela/internal/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/internal/dataentry/uiconfig"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
)

func configFrom(t *testing.T, doc string) *httpapi.Config {
	t.Helper()
	var cfg httpapi.Config
	if err := yaml.Unmarshal([]byte(doc), &cfg); err != nil {
		t.Fatal(err)
	}
	return &cfg
}

func serveConfig(t *testing.T, cfg *httpapi.Config, method string) *httptest.ResponseRecorder {
	t.Helper()
	c := configRoute{
		state: func() *httpapi.Schema { return &httpapi.Schema{Cfg: cfg} },
		apiCfg: func(_ *http.Request, s *httpapi.Schema) v1.Config {
			if s.Cfg != cfg {
				t.Error("apiCfg got another snapshot than the route loaded")
			}
			return v1.Config{App: v1.AppConfig{Name: "api part"}}
		},
	}
	w := httptest.NewRecorder()
	c.serve(w, httptest.NewRequest(method, "/api/v1/_config", http.NoBody))
	return w
}

// TestConfigRoute_AddsUIKeys pins that `_config` serves the API part as
// httpapi built it plus the UI's quick_entry and about, and drops an about
// link that fails the load-time rule.
func TestConfigRoute_AddsUIKeys(t *testing.T) {
	cfg := configFrom(t, "quick_entry: {form: f, list: l, shortcut: Alt+F2}\n"+
		"app: {about: {version: v1, links: [{label: Help, url: /help}, {label: Bad, url: 'javascript:x'}]}}\n")
	w := serveConfig(t, cfg, http.MethodGet)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-cache, no-store, must-revalidate" {
		t.Errorf("Cache-Control = %q", got)
	}
	var got v1.Config
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := v1.AppConfig{
		Name:       "api part",
		QuickEntry: &v1.QuickEntry{Form: "f", List: "l", Shortcut: "Alt+F2"},
		About:      &v1.AppAbout{Version: "v1", Links: []v1.AppAboutLink{{Label: "Help", URL: "/help"}}},
	}
	if !reflect.DeepEqual(got.App, want) {
		t.Errorf("app = %+v, want %+v", got.App, want)
	}
}

// TestConfigRoute_WireShape pins the JSON of quick_entry and about, which
// the SPA reads (frontend/src/types/config.ts).
func TestConfigRoute_WireShape(t *testing.T) {
	w := serveConfig(t, configFrom(t, "quick_entry: {form: f}\napp: {about: {version: v1}}\n"), http.MethodGet)
	body := w.Body.String()
	for _, frag := range []string{`"quick_entry":{"form":"f"}`, `"about":{"version":"v1"}`} {
		if !strings.Contains(body, frag) {
			t.Errorf("body lacks %s: %s", frag, body)
		}
	}
	w = serveConfig(t, configFrom(t, "version: '1'\n"), http.MethodGet)
	if strings.Contains(w.Body.String(), "quick_entry") || strings.Contains(w.Body.String(), `"about"`) {
		t.Errorf("unset keys served: %s", w.Body.String())
	}
}

func TestConfigRoute_Errors(t *testing.T) {
	if w := serveConfig(t, configFrom(t, ""), http.MethodPost); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST status = %d", w.Code)
	}
	w := serveConfig(t, configFrom(t, "quick_entry: [a]\n"), http.MethodGet)
	if w.Code != http.StatusInternalServerError || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("undecodable quick_entry = %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if strings.Contains(w.Body.String(), "quick_entry") {
		t.Errorf("500 leaks the cause: %s", w.Body.String())
	}
}

func TestAboutWire(t *testing.T) {
	if got := aboutWire(uiconfig.AboutConfig{}); got != nil {
		t.Errorf("empty about = %+v, want nil", got)
	}
	if got := aboutWire(uiconfig.AboutConfig{Links: []uiconfig.AboutLink{{Label: "x", URL: "data:x"}}}); got != nil {
		t.Errorf("only invalid links = %+v, want nil", got)
	}
}
