package httpapi

import (
	"strings"
	"testing"
)

// TestLoadConfig_OldUISectionsMoveToDeck pins TKT-HTMV6G1's first acceptance
// criterion on the rela side: a data-entry.yaml with the old top-level
// quick_entry: and app.about: loads through the in-memory migration into the
// ui.deck block. rela-deck tests that /api/v1/_config serves them.
func TestLoadConfig_OldUISectionsMoveToDeck(t *testing.T) {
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
}
