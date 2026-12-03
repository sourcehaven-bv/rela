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

func TestValidateConfig_UISections(t *testing.T) {
	cases := []struct {
		name, yaml, wantErr string
	}{
		{"absent", "", ""},
		{"both keys", "quick_entry: {form: new_todo}\napp:\n  name: x\n  about:\n    version: \"2026.11\"\n" +
			"    links:\n      - {label: Help, url: https://help.example.com/}\n      - {label: Terms, url: /terms}\n", ""},
		{"quick entry unknown form", "quick_entry: {form: nope}", `quick_entry: references unknown form "nope"`},
		{"quick entry shortcut", "quick_entry: {form: new_todo, shortcut: Cmd+V}", "needs Shift or Alt"},
		{"quick entry not a map", "quick_entry: [a]", "quick_entry:"},
		{"about link javascript", "app: {about: {links: [{label: x, url: 'javascript:alert(1)'}]}}",
			`app.about.links[0].url: "javascript:alert(1)"`},
		{"about link without url", "app: {about: {links: [{label: Help}]}}", `app.about.links[0].url: ""`},
		{"about link without label", "app: {about: {links: [{url: /help}]}}", "app.about.links[0]: label is required"},
		{"about unknown key", "app: {about: {vers: '1'}}", `app.about: unknown key "vers"`},
		{"about link unknown key", "app: {about: {links: [{label: x, url: /x, href: /y}]}}",
			`app.about.links[0]: unknown key "href"`},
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
	cfg, err := load(t, "quick_entry: {form: new_todo, shortcut: Alt+F2}\napp: {about: {version: v1, "+
		"links: [{label: Help, url: /help}]}}\n")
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
	var cfg dataentryconfig.Config
	if err := yaml.Unmarshal([]byte("quick_entry: [a]\napp: {about: [b]}\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := Of(uiconf.New(&cfg)); err == nil || !strings.Contains(err.Error(), "quick_entry") {
		t.Fatalf("err = %v", err)
	}
	cfg.QuickEntry = dataentryconfig.UISection{}
	if _, err := Of(uiconf.New(&cfg)); err == nil || !strings.Contains(err.Error(), "app.about") {
		t.Fatalf("err = %v", err)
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
