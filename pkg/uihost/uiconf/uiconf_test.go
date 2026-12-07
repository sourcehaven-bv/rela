package uiconf

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func init() {
	RegisterUI("test", func(UISection, *Config) []string { return nil })
}

func TestWrappers(t *testing.T) {
	if !ValidAccountLink("https://example.org") || ValidAccountLink("javascript:alert(1)") {
		t.Error("ValidAccountLink does not follow rela's rule")
	}
	if !ValidContactEmail("a@example.org") || ValidContactEmail("not an address") {
		t.Error("ValidContactEmail does not follow rela's rule")
	}
	if got := UnknownKeysIn("ui", map[string]any{"a": 1, "b": 2}, []string{"a"}); len(got) != 1 {
		t.Errorf("UnknownKeysIn = %v, want the one unknown key", got)
	}
	if got := UnknownKeysInList("ui", []any{map[string]any{"x": 1}}, []string{"a"}); len(got) != 1 {
		t.Errorf("UnknownKeysInList = %v, want the one unknown key", got)
	}
	if err := ValidateThemeManifest(&ThemeManifest{}); err == nil {
		t.Error("ValidateThemeManifest(empty) = nil, want an error")
	}
	if got := UIMessagePath("test", ": bad"); got != "ui.test: bad" {
		t.Errorf("UIMessagePath(block) = %q", got)
	}
	if got := UIMessagePath("test", "a: bad"); got != "ui.test.a: bad" {
		t.Errorf("UIMessagePath(key) = %q", got)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("RegisterUI with a nil validator did not panic")
			}
		}()
		RegisterUI("other", nil)
	}()
}

func TestConfigReadsSections(t *testing.T) {
	doc := `app:
  name: Tracker
account:
  contact_email: a@example.org
palette:
  primary: "#112233"
ui:
  test:
    a: 1
  deck:
    quick_entry:
      form: new_todo
forms:
  new_todo:
    entity_type: todo
lists:
  todos:
    entity_type: todo
    assign:
      status: open
actions:
  done:
    key: d
`
	var cfg Config
	if err := yaml.Unmarshal([]byte(doc), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.App().Name != "Tracker" || cfg.Account() == nil || cfg.Palette() == nil {
		t.Errorf("sections = %+v %+v %+v, want app, account and palette", cfg.App(), cfg.Account(), cfg.Palette())
	}
	if cfg.UI("test").IsZero() {
		t.Error("UI(test) is empty, want the block of the linked UI")
	}
	if !cfg.UI("deck").IsZero() {
		t.Error("UI(deck) is set, but no UI named deck is linked")
	}
	if !cfg.UI("sail").IsZero() {
		t.Error("UI(sail) is set, want zero")
	}
	if et, ok := cfg.FormEntityType("new_todo"); !ok || et != "todo" {
		t.Errorf("FormEntityType = %q %v, want todo true", et, ok)
	}
	if et, assign, ok := cfg.ListAssign("todos"); !ok || !assign || et != "todo" {
		t.Errorf("ListAssign = %q %v %v, want todo true true", et, assign, ok)
	}
	if got := cfg.ActionKeys()["done"]; got != "d" {
		t.Errorf("ActionKeys()[done] = %q, want d", got)
	}
	if err := yaml.Unmarshal([]byte("app: [1"), &cfg); err == nil {
		t.Error("Unmarshal of bad YAML = nil, want an error")
	}
}

func TestZeroConfig(t *testing.T) {
	for _, cfg := range []*Config{nil, {}, New(nil)} {
		if cfg.App().Name != "" || cfg.Account() != nil || cfg.Palette() != nil || !cfg.UI("deck").IsZero() ||
			cfg.ActionKeys() != nil {

			t.Errorf("%v: want empty sections", cfg)
		}
		if _, ok := cfg.FormEntityType("x"); ok {
			t.Error("FormEntityType on zero Config reports a form")
		}
		if _, _, ok := cfg.ListAssign("x"); ok {
			t.Error("ListAssign on zero Config reports a list")
		}
	}
}
