package transform_test

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/transform"
)

func TestFormatValue_Rows(t *testing.T) {
	t.Parallel()
	rows := []any{
		map[string]any{"item": "flour", "grams": "200"},
		map[string]any{"item": "milk"},
	}
	if got, want := transform.FormatValue(rows), "grams: 200, item: flour; item: milk"; got != want {
		t.Fatalf("FormatValue = %q, want %q", got, want)
	}
}
