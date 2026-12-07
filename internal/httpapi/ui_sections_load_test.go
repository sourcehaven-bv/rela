package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/dataentry"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// TestLoadConfig_OldUISectionsServeUnchanged pins TKT-HTMV6G1's first
// acceptance criterion: a data-entry.yaml with the old top-level
// quick_entry: and app.about: loads through the in-memory migration, and
// /api/v1/_config still serves both, from Deck's ui.deck block.
func TestLoadConfig_OldUISectionsServeUnchanged(t *testing.T) {
	app, fs := setupReloadTestApp(t)
	old := strings.Replace(testReloadConfigYAML, "  name: \"Test App\"\n",
		"  name: \"Test App\"\n  about:\n    version: v1\n    links: [{label: Help, url: /help}]\n", 1) +
		"quick_entry:\n  form: create_ticket\n  shortcut: Alt+F2\n"
	if err := fs.WriteFile(app.paths.Root+"/"+ConfigFile, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.reloadConfig(); err != nil {
		t.Fatalf("reloadConfig: %v\n%s", err, old)
	}
	if app.Cfg().UI["deck"].IsZero() {
		t.Fatal("the load did not move the old keys to ui.deck")
	}
	if err := app.SetSecurityConfig(SecurityConfig{BindAddress: "127.0.0.1:8080"}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/_config", http.NoBody)
	r.Host = "127.0.0.1:8080"
	r.Header.Set("Origin", "http://127.0.0.1:8080")
	w := httptest.NewRecorder()
	app.NewRouter(WithUI(dataentry.Builder())).ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var got v1.Config
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if want := (&v1.QuickEntry{Form: "create_ticket", Shortcut: "Alt+F2"}); !reflect.DeepEqual(got.App.QuickEntry, want) {
		t.Errorf("quick_entry = %+v, want %+v", got.App.QuickEntry, want)
	}
	want := &v1.AppAbout{Version: "v1", Links: []v1.AppAboutLink{{Label: "Help", URL: "/help"}}}
	if !reflect.DeepEqual(got.App.About, want) {
		t.Errorf("about = %+v, want %+v", got.App.About, want)
	}
}
