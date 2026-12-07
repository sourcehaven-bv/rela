package uiconfig

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

// load decodes doc after a form block and runs this package's validator on
// it. rela's own checks do not run; that rela calls the registered
// validator is tested in rela.
func load(t *testing.T, doc string) (*uiconf.Config, error) {
	t.Helper()
	data := []byte("version: \"1.0\"\nforms:\n  new_todo:\n    entity_type: todo\n    fields:\n" +
		"      - property: title\n" + doc)
	var cfg uiconf.Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if errs := validate(data, &cfg); len(errs) > 0 {
		return &cfg, errors.New(strings.Join(errs, "; "))
	}
	return &cfg, nil
}

func TestValidate_UISections(t *testing.T) {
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
	got, err := Of(cfg)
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
	if got, err := Of(uiconf.New(nil)); err != nil || got.QuickEntry != nil || len(got.About.Links) != 0 {
		t.Fatalf("Of(empty) = %+v, %v", got, err)
	}
}

func TestOf_DecodeError(t *testing.T) {
	cases := []struct{ name, doc, want string }{
		{"quick entry first", "quick_entry: [a]\napp: {about: [b]}\n", "quick_entry"},
		{"about", "app: {about: [b]}\n", "app.about"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var cfg uiconf.Config
			if err := yaml.Unmarshal([]byte(tc.doc), &cfg); err != nil {
				t.Fatal(err)
			}
			if _, err := Of(&cfg); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to name %s", err, tc.want)
			}
		})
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
