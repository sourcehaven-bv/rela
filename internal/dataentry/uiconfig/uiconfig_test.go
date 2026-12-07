package uiconfig

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

func testMeta(t *testing.T) *metamodel.Metamodel {
	t.Helper()
	mm, err := metamodel.Parse([]byte("entities:\n  todo:\n    label: Todo\n    id_type: manual\n" +
		"    properties:\n      title: {type: string}\n"))
	if err != nil {
		t.Fatal(err)
	}
	return mm
}

// load runs the one validation entry point on doc, with this package's
// validator registered by init.
func load(t *testing.T, doc string) (*dataentryconfig.Config, error) {
	t.Helper()
	data := []byte("version: \"1.0\"\nforms:\n  new_todo:\n    entity_type: todo\n    fields:\n" +
		"      - property: title\n" + doc)
	var cfg dataentryconfig.Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return &cfg, dataentryconfig.ValidateConfig(data, &cfg, testMeta(t))
}

func TestValidateConfig_UIDeck(t *testing.T) {
	cases := []struct {
		name, yaml, wantErr string
	}{
		{"absent", "", ""},
		{"both keys", "ui:\n  deck:\n    quick_entry: {form: new_todo}\n    about:\n      version: \"2026.11\"\n" +
			"      links:\n        - {label: Help, url: https://help.example.com/}\n        - {label: Terms, url: /terms}\n", ""},
		{"null block", "ui: {deck: }", ""},
		{"other UI unchecked", "ui: {sail: {quick_entry: {form: nope}}}", ""},
		{"quick entry unknown form", "ui: {deck: {quick_entry: {form: nope}}}",
			`ui.deck.quick_entry: references unknown form "nope"`},
		{"quick entry shortcut", "ui: {deck: {quick_entry: {form: new_todo, shortcut: Cmd+V}}}",
			"ui.deck.quick_entry: shortcut"},
		{"quick entry not a map", "ui: {deck: {quick_entry: [a]}}", "ui.deck.quick_entry:"},
		{"quick entry unknown key", "ui: {deck: {quick_entry: {form: new_todo, hotkey: x}}}",
			`ui.deck.quick_entry: unknown key "hotkey"`},
		{"block unknown key", "ui: {deck: {quick_entri: {form: new_todo}}}", `ui.deck: unknown key "quick_entri"`},
		{"block not a map", "ui: {deck: [a]}", "ui.deck: must be a mapping"},
		{"about link javascript", "ui: {deck: {about: {links: [{label: x, url: 'javascript:alert(1)'}]}}}",
			`ui.deck.about.links[0].url: "javascript:alert(1)"`},
		{"about link without url", "ui: {deck: {about: {links: [{label: Help}]}}}", `ui.deck.about.links[0].url: ""`},
		{"about link without label", "ui: {deck: {about: {links: [{url: /help}]}}}",
			"ui.deck.about.links[0]: label is required"},
		{"about unknown key", "ui: {deck: {about: {vers: '1'}}}", `ui.deck.about: unknown key "vers"`},
		{"about link unknown key", "ui: {deck: {about: {links: [{label: x, url: /x, href: /y}]}}}",
			`ui.deck.about.links[0]: unknown key "href"`},
		{"old quick entry", "quick_entry: {form: new_todo}", "quick_entry: moved to ui.deck.quick_entry"},
		{"old about", "app: {about: {version: v1}}", "app.about: moved to ui.deck.about"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := load(t, tc.yaml)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestOf(t *testing.T) {
	cfg, err := load(t, "ui:\n  deck:\n    quick_entry: {form: new_todo, shortcut: Alt+F2}\n"+
		"    about: {version: v1, links: [{label: Help, url: /help}]}\n")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Of(uiconf.New(cfg))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		QuickEntry: &QuickEntry{Form: "new_todo", Shortcut: "Alt+F2"},
		About:      AboutConfig{Version: "v1", Links: []AboutLink{{Label: "Help", URL: "/help"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Of = %+v, want %+v", got, want)
	}
	if got, err := Of(nil); err != nil || got.QuickEntry != nil {
		t.Fatalf("Of(nil) = %+v, %v", got, err)
	}
	if got, err := Of(uiconf.New(&dataentryconfig.Config{})); err != nil || got.QuickEntry != nil || len(got.About.Links) != 0 {
		t.Fatalf("Of(empty) = %+v, %v", got, err)
	}
}

func TestOf_DecodeError(t *testing.T) {
	for _, tc := range []struct{ doc, want string }{
		{"ui: {deck: {quick_entry: [a]}}\n", "ui.deck.quick_entry: "},
		{"ui: {deck: {about: [b]}}\n", "ui.deck.about: "},
		{"ui: {deck: [c]}\n", "ui.deck: yaml:"},
	} {
		var cfg dataentryconfig.Config
		if err := yaml.Unmarshal([]byte(tc.doc), &cfg); err != nil {
			t.Fatal(err)
		}
		if _, err := Of(uiconf.New(&cfg)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.doc, err, tc.want)
		}
	}
}

// TestQuickEntryOf pins that the desktop hotkey reads quick_entry alone,
// so a bad about block cannot take it away.
func TestQuickEntryOf(t *testing.T) {
	sec := func(doc string) uiconf.UISection {
		var cfg dataentryconfig.Config
		if err := yaml.Unmarshal([]byte(doc), &cfg); err != nil {
			t.Fatal(err)
		}
		return cfg.UI[UIName]
	}
	q, err := QuickEntryOf(sec("ui: {deck: {quick_entry: {form: f, shortcut: Alt+F2}, about: [bad]}}\n"))
	if err != nil || q == nil || q.Shortcut != "Alt+F2" {
		t.Fatalf("QuickEntryOf = %+v, %v", q, err)
	}
	if q, err := QuickEntryOf(sec("ui: {deck: {about: {}}}\n")); err != nil || q != nil {
		t.Fatalf("no quick entry: %+v, %v", q, err)
	}
	if _, err := QuickEntryOf(sec("ui: {deck: {quick_entry: [a]}}\n")); err == nil ||
		!strings.Contains(err.Error(), "ui.deck.quick_entry: ") {

		t.Fatalf("bad quick entry: %v", err)
	}
	if _, err := QuickEntryOf(sec("ui: {deck: [a]}\n")); err == nil || !strings.Contains(err.Error(), "ui.deck: ") {
		t.Fatalf("bad block: %v", err)
	}
}

func TestServedLinks(t *testing.T) {
	a := AboutConfig{Links: []AboutLink{
		{Label: "Help", URL: "https://help.example.com/"},
		{Label: "x", URL: "data:x"},
		{Label: " ", URL: "/blank"},
	}}
	got := a.ServedLinks()
	if len(got) != 1 || got[0].Label != "Help" {
		t.Fatalf("ServedLinks = %+v", got)
	}
}
