package uiconf

import "testing"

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
	RegisterUIValidator(func([]byte, *Config) []string { return nil })
}
