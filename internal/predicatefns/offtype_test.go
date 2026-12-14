package predicatefns

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestOffType(t *testing.T) {
	meta := &metamodel.Metamodel{Types: map[string]metamodel.CustomType{"level": {Values: []string{"low", "high"}}}}
	for _, tc := range []struct {
		name string
		prop metamodel.PropertyDef
		raw  any
		want bool
	}{
		{"integer", metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger}, 5, false},
		{"integer as text", metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger}, "5", false},
		{"bad integer", metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger}, "5.000", true},
		{"absent", metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger}, nil, false},
		{"empty", metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger}, "", false},
		{"decimal", metamodel.PropertyDef{Type: metamodel.PropertyTypeDecimal}, "2.50", false},
		{"bad decimal", metamodel.PropertyDef{Type: metamodel.PropertyTypeDecimal}, "2,50", true},
		{"date", metamodel.PropertyDef{Type: metamodel.PropertyTypeDate}, "2026-01-31", false},
		{"bad date", metamodel.PropertyDef{Type: metamodel.PropertyTypeDate}, "soon", true},
		{"bad boolean", metamodel.PropertyDef{Type: metamodel.PropertyTypeBoolean}, "yes", true},
		{"number in a string", metamodel.PropertyDef{Type: metamodel.PropertyTypeString}, 2024, true},
		{"number in a custom type", metamodel.PropertyDef{Type: "level"}, 3, true},
		{"list", metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger, List: true}, []any{1, 2}, false},
		{"list with a bad element", metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger, List: true},
			[]any{1, "x"}, true},
		{"list with a null", metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger, List: true}, []any{1, nil}, true},
		{"one value for a list", metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger, List: true}, 1, false},
		{"file", metamodel.PropertyDef{Type: metamodel.PropertyTypeFile}, 5, false},
		{"rows", metamodel.PropertyDef{Type: metamodel.PropertyTypeRows}, "x", false},
		{"roll-up", metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger, Rollup: &metamodel.RollupDef{}}, "x", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := OffType(meta, &tc.prop, tc.raw); got != tc.want {
				t.Errorf("OffType(%v) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}
