package visibility_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/rollup"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

const rowsRollupMeta = `version: "1.0"
entities:
  recipe:
    label: Recipe
    id_prefix: "REC-"
    properties:
      lines:
        type: rows
        rows:
          max: 10
          fields:
            grams: {type: integer}
            qty: {type: integer}
      servings: {type: integer}
      weighted: {type: integer, rollup: {rows: lines, sum: grams, times: qty, scale: servings}}
      line_count: {type: integer, rollup: {rows: lines, count: true}}
      total: {type: integer, rollup: {rows: lines, sum: grams}}
`

// TestRollups_Rows pins the two gates: a rows roll-up has a value only where
// the reader may see both the roll-up and its source rows property.
func TestRollups_Rows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	meta, err := metamodel.Parse([]byte(rowsRollupMeta))
	if err != nil {
		t.Fatal(err)
	}
	set, err := rollup.Compile(meta)
	if err != nil {
		t.Fatal(err)
	}
	st := memstore.New()
	e := entity.New("REC-1", "recipe")
	e.Properties["lines"] = []any{map[string]any{"grams": 200, "qty": 2}, map[string]any{"grams": 50, "qty": 1}}
	e.Properties["servings"] = 3
	if err := st.CreateEntity(ctx, e); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		fields visibility.FieldScoper
		want   string
	}{
		{"all visible", visibility.NopRedactor{}, "map[line_count:2 total:250 weighted:1350]"},
		{"roll-up hidden", gatedFields{"total"}, "map[line_count:2 weighted:1350]"},
		{"scale hidden", gatedFields{"servings"}, "map[line_count:2 total:250]"},
		{"source hidden", gatedFields{"lines"}, "map[]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, err := visibility.NewRollups(set, st, visibility.AllowAllReadQueries{}, tc.fields)
			if err != nil {
				t.Fatal(err)
			}
			got := r.Values(ctx, "recipe", []entity.Ref{e.Ref()}, store.TrivialScope(), nil)
			if fmt.Sprint(got["REC-1"]) != tc.want {
				t.Errorf("values = %v, want %s", got["REC-1"], tc.want)
			}
		})
	}
}
