package cli

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// TestCLI_ChecksUIKeys pins that the CLI links Deck's checks: a bad
// ui.deck.quick_entry shortcut is refused, not accepted unchecked.
func TestCLI_ChecksUIKeys(t *testing.T) {
	mm, err := metamodel.Parse([]byte("entities:\n  todo:\n    label: Todo\n    id_type: manual\n" +
		"    properties:\n      title: {type: string}\n"))
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("forms:\n  f:\n    entity_type: todo\n    fields:\n      - property: title\n" +
		"ui: {deck: {quick_entry: {form: f, shortcut: Cmd+V}}}\n")
	var cfg dataentryconfig.Config
	if err = yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	err = dataentryconfig.ValidateConfig(data, &cfg, mm)
	if err == nil || !strings.Contains(err.Error(), "Shift or Alt") {
		t.Fatalf("err = %v, want the shortcut check", err)
	}
}
