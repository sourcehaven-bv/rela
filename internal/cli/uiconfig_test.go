package cli

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// TestCLI_ChecksUIKeys pins that the CLI links Deck's checks and that rela
// runs them on ui.deck with the block's path in front: a bad block is
// refused, not accepted unchecked, and the moved keys are refused by name.
func TestCLI_ChecksUIKeys(t *testing.T) {
	mm, err := metamodel.Parse([]byte("entities:\n  todo:\n    label: Todo\n    id_type: manual\n" +
		"    properties:\n      title: {type: string}\n"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, doc, want string }{
		{"valid", "ui: {deck: {quick_entry: {form: f}, about: {version: v1}}}", ""},
		{"shortcut", "ui: {deck: {quick_entry: {form: f, shortcut: Cmd+V}}}", "ui.deck.quick_entry: shortcut"},
		{"unknown form", "ui: {deck: {quick_entry: {form: nope}}}", `ui.deck.quick_entry: references unknown form "nope"`},
		{"block unknown key", "ui: {deck: {quick_entri: {form: f}}}", `ui.deck: unknown key "quick_entri"`},
		{"about link", "ui: {deck: {about: {links: [{label: x, url: 'javascript:x'}]}}}", "ui.deck.about.links[0].url"},
		{"block not a map", "ui: {deck: [a]}", "ui.deck: must be a mapping"},
		{"other UI unchecked", "ui: {sail: {quick_entry: {form: nope}}}", ""},
		{"old quick entry", "quick_entry: {form: f}", "quick_entry: moved to ui.deck.quick_entry"},
		{"old about", "app: {about: {version: v1}}", "app.about: moved to ui.deck.about"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte("forms:\n  f:\n    entity_type: todo\n    fields:\n      - property: title\n" + tc.doc + "\n")
			var cfg dataentryconfig.Config
			if err := yaml.Unmarshal(data, &cfg); err != nil {
				t.Fatal(err)
			}
			err := dataentryconfig.ValidateConfig(data, &cfg, mm)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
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
