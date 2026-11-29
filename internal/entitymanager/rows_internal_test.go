package entitymanager

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestRowsShapeAsWarning(t *testing.T) {
	t.Parallel()
	bad := []any{map[string]any{"a": 1}, map[string]any{"a": 2}}
	shape := func() []*metamodel.ValidationError {
		return []*metamodel.ValidationError{{Type: metamodel.ValidationErrorRowsShape, Property: "lines"}}
	}
	old := entity.New("X-1", "x")
	old.Properties["lines"] = bad
	tests := []struct {
		name string
		old  *entity.Entity
		new  any
		hard bool
	}{
		{"unchanged value is a warning", old, []any{map[string]any{"a": 1}, map[string]any{"a": 2}}, false},
		{"changed value is refused", old, []any{map[string]any{"a": 3}}, true},
		{"no stored entity is refused", nil, bad, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := rowsShapeAsWarning(shape(), tc.old, map[string]any{"lines": tc.new})
			if hard := len(structuralErrors(got)) > 0; hard != tc.hard {
				t.Fatalf("hard = %v, want %v", hard, tc.hard)
			}
		})
	}
	if got := withoutRowsShape(shape()); len(got) != 0 {
		t.Fatalf("withoutRowsShape = %v, want none", got)
	}
}
