package ingestspec

import (
	"slices"
	"testing"
)

func TestTemplateRefs(t *testing.T) {
	tests := []struct {
		name string
		tmpl string
		want []string
	}{
		{"none", "plain text", nil},
		{"one", "{{body.a}}", []string{"body.a"}},
		{"spaced", "{{ body.a }}", []string{"body.a"}},
		{"several", "x {{a}} y {{b}}", []string{"a", "b"}},
		{"empty", "{{}}", []string{""}},
		{"unclosed", "{{a}} {{b", []string{"a"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := TemplateRefs(tc.tmpl); !slices.Equal(got, tc.want) {
				t.Errorf("TemplateRefs(%q) = %q, want %q", tc.tmpl, got, tc.want)
			}
		})
	}
}
