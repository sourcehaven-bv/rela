package entity_test

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

func TestSameValue(t *testing.T) {
	tests := []struct {
		name string
		a, b any
		want bool
	}{
		{"int and float64", 1, 1.0, true},
		{"int64 and float64", int64(5), float64(5), true},
		{"different numbers", 1, 2, false},
		{"number and string", 1, "1", false},
		{"lists of different Go types", []any{"a"}, []string{"a"}, true},
		{"nil and nil", nil, nil, true},
		{"nil and value", nil, "a", false},
		{"bools", true, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := entity.SameValue(tc.a, tc.b); got != tc.want {
				t.Errorf("SameValue(%v, %v) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}
