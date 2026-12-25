package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// The display format reaches the SPA unchanged: currency for amounts
// (TKT-SVLQQ6) and link for URL strings (TKT-0101IO4).
func TestToV1PropertyDef_Display(t *testing.T) {
	meta := &metamodel.Metamodel{}
	tests := []struct {
		name    string
		display *metamodel.PropertyDisplay
		want    *v1.PropertyDisplay
	}{
		{"unset", nil, nil},
		{"currency", &metamodel.PropertyDisplay{Currency: "EUR"}, &v1.PropertyDisplay{Currency: "EUR"}},
		{"link", &metamodel.PropertyDisplay{Link: true}, &v1.PropertyDisplay{LinkDisplay: v1.LinkDisplay{Link: true}}},
		{
			"link text",
			&metamodel.PropertyDisplay{Link: true, LinkText: "Website"},
			&v1.PropertyDisplay{LinkDisplay: v1.LinkDisplay{Link: true, LinkText: "Website"}},
		},
		{"image", &metamodel.PropertyDisplay{Image: true}, &v1.PropertyDisplay{Image: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pd := metamodel.PropertyDef{Type: metamodel.PropertyTypeString, Display: tt.display}
			got := toV1PropertyDef(meta, pd).Display
			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Errorf("Display = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// The SPA learns which property the server numbers (TKT-YGCBXGR).
func TestToV1PropertyDef_Sequence(t *testing.T) {
	pd := metamodel.PropertyDef{Type: metamodel.PropertyTypeString, Sequence: &metamodel.SequenceDef{Format: "{number}"}}
	got := toV1PropertyDef(&metamodel.Metamodel{}, pd)
	if !got.IsSequence {
		t.Error("sequence flag is unset")
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Sequence bool `json:"sequence"`
	}
	if err := json.Unmarshal(data, &wire); err != nil || !wire.Sequence {
		t.Fatalf("expected sequence=true on the wire, got %s (error %v)", data, err)
	}
}
