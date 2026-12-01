package dataentryconfig

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestValidateConfig_UISectionsFailClosed pins that a build without a
// registered UI validator refuses a UI section instead of accepting it
// unchecked. This package's tests register none.
func TestValidateConfig_UISectionsFailClosed(t *testing.T) {
	cases := []struct {
		name, yaml, wantErr string
	}{
		{"none", "", ""},
		{"null quick entry", "quick_entry:\n", ""},
		{"quick entry", "quick_entry: {form: x}", "quick_entry: this build has no web UI"},
		{"about", "app: {about: {version: '1'}}", "app.about: this build has no web UI"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte("version: \"1.0\"\n" + tc.yaml)
			var cfg Config
			if err := yaml.Unmarshal(data, &cfg); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			err := ValidateConfig(data, &cfg, testMetamodel())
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

func TestUISection_DecodeAndMarshal(t *testing.T) {
	var cfg Config
	if err := yaml.Unmarshal([]byte("quick_entry: {form: f, shortcut: Cmd+Shift+K}\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	var got struct{ Form, Shortcut string }
	if err := cfg.QuickEntry.Decode(&got); err != nil || got.Form != "f" || got.Shortcut != "Cmd+Shift+K" {
		t.Fatalf("decode = %+v, %v", got, err)
	}
	out, err := yaml.Marshal(cfg.QuickEntry)
	if err != nil || !strings.Contains(string(out), "form: f") {
		t.Fatalf("marshal = %q, %v", out, err)
	}
	if !(UISection{}).IsZero() {
		t.Fatal("zero section not IsZero")
	}
	if err := (UISection{}).Decode(&got); err != nil {
		t.Fatal(err)
	}
}

func TestRegisterUIValidator_Nil(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("nil validator accepted")
		}
	}()
	RegisterUIValidator(nil)
}
