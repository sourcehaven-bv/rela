package uiconf

import (
	"strings"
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

func TestFormCondition(t *testing.T) {
	kinds := map[string]string{"active": "boolean", "count": "integer", "score": "decimal", "title": "string", "empty": "string"}
	values := map[string]string{"active": "true", "count": "3", "score": "1.5", "title": "Open", "secret": "hidden"}
	for _, tc := range []struct {
		expr       string
		want, fail bool
	}{
		{"(form.empty or 'anon') == 'anon'", true, false},
		{"not (form.score >= 2) and form.count <= 3", true, false},
		{"form.empty > 0", false, false},
		{"form.active and 'yes' or 'no' == 'yes'", true, false},
		{"form.count ~= 4 and form.title != 'Done'", true, false},
		{"form.count < '10' and form.score > 0", true, false},
		{"form.title == 'Open' and form.active", true, false},
		{"form.active == true and form.count >= 3", true, false},
		{"form.score < 2 and form.title == 'Open'", true, false},
		{"form.title == 'done' or form.active == false", false, false},
		{"form.empty == nil", true, false},
		{"form.secret == 'hidden'", false, true},
		{"form.title ==", false, true},
		{"related(form, 'owns', {})", false, true},
		{"form.count == 3", true, false},
		{"form.active == 'true'", true, false},
		{"form.count == '3'", true, false},
		{"form.title =~ '^Op'", true, false},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			got, err := FormCondition(t.Context(), tc.expr, kinds, values)
			if (err != nil) != tc.fail || got != tc.want {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
	for _, bad := range []string{"NaN", "Inf", "oops"} {
		values["count"] = bad
		if _, err := FormCondition(t.Context(), "form.count > 1", kinds, values); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestInvalidFormConditions(t *testing.T) {
	kinds := map[string]string{"title": "string", "constructor": "string"}
	for _, source := range []string{
		"", "(", "(true", "true false", "form.constructor", "form.title()", "form[title]", "form.title =~ form.title",
		"form.title =~ '['", "form.title =~ '" + strings.Repeat("x", 201) + "'", "form.title == 'oops",
		strings.Repeat("not ", 501) + "true", strings.Repeat("x", 32769),
	} {
		if _, err := ParseFormExpr(source, kinds); err == nil {
			t.Errorf("accepted %.80q", source)
		}
	}
}

func TestRegisterLayoutUIRefusesInvalidRegistration(t *testing.T) {
	for _, v := range []UIValidator{nil, func(UISection, *Config) []string { return nil }} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("accepted a nil validator or second UI")
				}
			}()
			RegisterLayoutUI("other", v)
		}()
	}
}
