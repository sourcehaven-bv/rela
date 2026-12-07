package cli

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// TestCLI_ChecksUIKeys pins that the CLI links the UI key checks: a bad
// quick_entry shortcut gets its own message, not the refusal of a build
// without them.
func TestCLI_ChecksUIKeys(t *testing.T) {
	mm, err := metamodel.Parse([]byte("entities:\n  todo:\n    label: Todo\n    id_type: manual\n" +
		"    properties:\n      title: {type: string}\n"))
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("forms:\n  f:\n    entity_type: todo\n    fields:\n      - property: title\n" +
		"quick_entry: {form: f, shortcut: Cmd+V}\n")
	var cfg dataentryconfig.Config
	if err = yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	err = dataentryconfig.ValidateConfig(data, &cfg, mm)
	if err == nil || !strings.Contains(err.Error(), "Shift or Alt") {
		t.Fatalf("err = %v, want the shortcut check", err)
	}

	data = []byte("forms:\n  f:\n    entity_type: todo\n    fields:\n      - property: title\n" +
		"quick_entry: {form: f}\napp: {about: {version: v1, links: [{label: Help, url: /help}]}}\n")
	cfg = dataentryconfig.Config{}
	if err = yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if err = dataentryconfig.ValidateConfig(data, &cfg, mm); err != nil {
		t.Fatalf("valid quick_entry and app.about refused: %v", err)
	}
}
