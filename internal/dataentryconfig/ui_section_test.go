package dataentryconfig

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func decodeUITestConfig(t *testing.T, doc string) ([]byte, *Config) {
	t.Helper()
	data := []byte("version: \"1.0\"\n" + doc)
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return data, &cfg
}

// fakeUI is a registered UI named fake whose validator requires `ok: true`
// and reports the cfg it was given.
func fakeUI(seen **Config) *registeredUI {
	return &registeredUI{name: "fake", validate: func(sec UISection, cfg *Config) []string {
		*seen = cfg
		var b struct{ OK bool }
		if err := sec.Decode(&b); err != nil {
			return []string{": " + err.Error()}
		}
		if !sec.IsZero() && !b.OK {
			return []string{"ok: must be true"}
		}
		if sec.IsZero() {
			return nil
		}
		return []string{": block checked"}
	}}
}

// TestCheckUISections covers the `ui:` rules with a registered UI and with
// none: the UI checks only its own block, other names pass, bad names and
// the moved keys are refused.
func TestCheckUISections(t *testing.T) {
	cases := []struct {
		name, yaml string
		noUI       bool
		want       []string
	}{
		{name: "absent", yaml: ""},
		{name: "own block", yaml: "ui: {fake: {ok: true}}", want: []string{"ui.fake: block checked"}},
		{name: "own block bad", yaml: "ui: {fake: {ok: false}}", want: []string{"ui.fake.ok: must be true"}},
		{name: "own block null", yaml: "ui: {fake: }"},
		{name: "other name", yaml: "ui: {sail: {anything: [1, 2]}}"},
		{name: "other name no UI", yaml: "ui: {sail: {anything: 1}, deck: {quick_entry: {form: x}}}", noUI: true},
		{name: "own block no UI", yaml: "ui: {fake: {ok: false}}", noUI: true},
		{name: "ui null", yaml: "ui:"},
		{name: "upper case name", yaml: "ui: {Deck: {}}", want: []string{`ui: UI name "Deck" must match`}},
		{name: "leading digit", yaml: "ui: {1deck: {}}", noUI: true, want: []string{`ui: UI name "1deck"`}},
		{name: "dot in name", yaml: "ui: {a.b: {}}", want: []string{`ui: UI name "a.b"`}},
		{name: "too long", yaml: "ui: {" + strings.Repeat("a", 33) + ": {}}", want: []string{"ui: UI name"}},
		{name: "longest", yaml: "ui: {" + strings.Repeat("a", 32) + ": {}}"},
		{name: "block not a map", yaml: "ui: {sail: 3}", want: []string{"ui.sail: must be a mapping"}},
		{name: "ui a list", yaml: "ui: [x]", want: []string{"ui: must be a mapping"}},
		{name: "ui a scalar", yaml: "ui: deck", noUI: true, want: []string{"ui: must be a mapping"}},
		{name: "own block not a map", yaml: "ui: {fake: [1]}", want: []string{"ui.fake: must be a mapping"}},
		{name: "old quick entry", yaml: "quick_entry: {form: x}",
			want: []string{"quick_entry: moved to ui.deck.quick_entry"}},
		{name: "old null quick entry", yaml: "quick_entry:", noUI: true,
			want: []string{"quick_entry: moved to ui.deck.quick_entry"}},
		{name: "old about", yaml: "app: {about: {version: '1'}}", noUI: true,
			want: []string{"app.about: moved to ui.deck.about"}},
		{name: "both quick entries", yaml: "quick_entry: {form: x}\nui: {deck: {quick_entry: {form: y}}}",
			want: []string{"quick_entry: moved to ui.deck.quick_entry"}},
		{name: "both abouts", yaml: "app: {about: {}}\nui: {deck: {about: {}}}",
			want: []string{"app.about: moved to ui.deck.about"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, cfg := decodeUITestConfig(t, tc.yaml)
			var seen *Config
			ui := fakeUI(&seen)
			if tc.noUI {
				ui = nil
			}
			got := checkUISections(ui, data, cfg)
			if len(got) != len(tc.want) {
				t.Fatalf("got %q, want %d errors like %q", got, len(tc.want), tc.want)
			}
			for i, w := range tc.want {
				if !strings.Contains(got[i], w) {
					t.Errorf("error %d = %q, want it to contain %q", i, got[i], w)
				}
			}
			if ui != nil && seen != cfg && !strings.Contains(tc.name, "not a map") {
				t.Error("the validator did not get the whole config")
			}
		})
	}
}

// TestValidateConfig_OldKeysNotUnknown pins that a leftover quick_entry is
// reported once, by the moved-key check, not also as an unknown key.
func TestValidateConfig_OldKeysNotUnknown(t *testing.T) {
	data, cfg := decodeUITestConfig(t, "quick_entry: {form: x}\napp: {about: {}}\n")
	err := ValidateConfig(data, cfg, testMetamodel())
	if err == nil {
		t.Fatal("old keys accepted")
	}
	msg := err.Error()
	if strings.Contains(msg, "rela migrate") {
		t.Errorf("a conflict promises a fix the migration cannot make: %v", err)
	}
	if strings.Contains(msg, "unknown key") {
		t.Errorf("a moved key is also reported as unknown: %v", err)
	}
	for _, want := range []string{"merge the two into ui.deck.quick_entry", "merge the two into ui.deck.about"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %v lacks %q", err, want)
		}
	}
}

// TestValidateConfig_UIWithoutRegisteredUI pins that this package's tests,
// which register no UI, accept any well-named block.
func TestValidateConfig_UIWithoutRegisteredUI(t *testing.T) {
	data, cfg := decodeUITestConfig(t, "ui: {deck: {quick_entry: {form: nope}}, sail: {x: 1}}\n")
	if err := ValidateConfig(data, cfg, testMetamodel()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUncheckedUISections(t *testing.T) {
	_, cfg := decodeUITestConfig(t, "ui: {deck: {a: 1}, dekc: {a: 1}, empty: , Bad: {a: 1}}\n")
	var seen *Config
	got := strings.Join(uncheckedUISections(nil, cfg), "\n")
	for _, want := range []string{"ui.deck: not checked by this build", "ui.dekc: not checked by this build"} {
		if !strings.Contains(got, want) {
			t.Errorf("no UI: %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "empty") || strings.Contains(got, "Bad") {
		t.Errorf("no UI: a null or badly named block is warned about: %q", got)
	}
	linked := fakeUI(&seen)
	linked.name = "deck"
	got = strings.Join(uncheckedUISections(linked, cfg), "\n")
	if got != "ui.dekc: no UI named dekc is linked; this block is not checked" {
		t.Errorf("deck linked: got %q", got)
	}
	if w := uiSectionWarnings(cfg); len(w) != 2 {
		t.Errorf("uiSectionWarnings = %q, want both blocks unchecked", w)
	}
	if w := CollectConfigWarnings(cfg, testMetamodel()); len(w) != 2 {
		t.Errorf("CollectConfigWarnings = %q, want the two unchecked blocks", w)
	}
}

// TestValidateConfig_UINotAMap pins that a `ui:` that is not a mapping
// decodes and is refused by name, not with a raw decode error.
func TestValidateConfig_UINotAMap(t *testing.T) {
	data, cfg := decodeUITestConfig(t, "ui: [x]\n")
	err := ValidateConfig(data, cfg, testMetamodel())
	if err == nil || !strings.Contains(err.Error(), "ui: must be a mapping") {
		t.Fatalf("err = %v", err)
	}
}

// TestUISectionFor pins that only the linked UI reads its block, so a
// block no validator checked never reaches a reader.
func TestUISectionFor(t *testing.T) {
	_, cfg := decodeUITestConfig(t, "ui: {deck: {a: 1}, sail: {b: 2}}\n")
	var seen *Config
	deck := fakeUI(&seen)
	deck.name = "deck"
	if uiSectionFor(deck, cfg, "deck").IsZero() {
		t.Error("the linked UI does not get its block")
	}
	if !uiSectionFor(deck, cfg, "sail").IsZero() {
		t.Error("another UI's block reached a reader")
	}
	if !uiSectionFor(nil, cfg, "deck").IsZero() {
		t.Error("a block reached a reader with no UI linked")
	}
	if !cfg.UISection("deck").IsZero() {
		t.Error("UISection serves a block in a build with no UI linked")
	}
}

func TestUISection_DecodeAndMarshal(t *testing.T) {
	_, cfg := decodeUITestConfig(t, "ui: {deck: {form: f, shortcut: Cmd+Shift+K}}\n")
	sec := cfg.UI["deck"]
	var got struct{ Form, Shortcut string }
	if err := sec.Decode(&got); err != nil || got.Form != "f" || got.Shortcut != "Cmd+Shift+K" {
		t.Fatalf("decode = %+v, %v", got, err)
	}
	out, err := yaml.Marshal(sec)
	if err != nil || !strings.Contains(string(out), "form: f") {
		t.Fatalf("marshal = %q, %v", out, err)
	}
	if !cfg.UI["sail"].IsZero() {
		t.Fatal("an absent block is not IsZero")
	}
	if !(UISection{}).IsZero() {
		t.Fatal("zero section not IsZero")
	}
	if err := (UISection{}).Decode(&got); err != nil {
		t.Fatal(err)
	}
}

func TestRegisterUI_Refuses(t *testing.T) {
	ok := func(UISection, *Config) []string { return nil }
	cases := []struct {
		name, ui string
		v        UIValidator
	}{
		{"nil validator", "deck", nil},
		{"bad name", "Deck", ok},
		{"empty name", "", ok},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("accepted")
				}
			}()
			RegisterUI(tc.ui, tc.v)
		})
	}
}

func TestRegisterUI_Twice(t *testing.T) {
	prev := linkedUI.Swap(nil)
	t.Cleanup(func() { linkedUI.Store(prev) })
	ok := func(UISection, *Config) []string { return nil }
	RegisterUI("fake", ok)
	defer func() {
		if recover() == nil {
			t.Fatal("a second registration was accepted")
		}
	}()
	RegisterUI("other", ok)
}

func TestRegisterLayoutUI(t *testing.T) {
	prev := linkedUI.Swap(nil)
	t.Cleanup(func() { linkedUI.Store(prev) })
	if LayoutUI() != "" {
		t.Fatal("unlinked UI exposed layouts")
	}
	RegisterLayoutUI("planner", func(UISection, *Config) []string { return nil })
	if LayoutUI() != "planner" {
		t.Fatal("missing configured layouts")
	}
}
