package rollup_test

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/rollup"
)

const rowsRollupSchema = `version: "1.0"
entities:
  recipe:
    label: Recipe
    id_prefix: "REC-"
    properties:
      name: {type: string}
      lines:
        type: rows
        rows:
          max: 10
          fields:
            grams: {type: decimal, scale: 2}
            pieces: {type: integer}
            item: {type: string}
      line_count: {type: integer, rollup: {rows: lines, count: true}}
      total_grams: {type: decimal, rollup: {rows: lines, sum: grams}}
      total_pieces: {type: integer, rollup: {rows: lines, sum: pieces}}
`

func rowsColumns(t *testing.T, src string) map[string]rollup.Column {
	t.Helper()
	meta, err := metamodel.Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	set, err := rollup.Compile(meta)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out := map[string]rollup.Column{}
	for _, c := range set.For("recipe") {
		out[c.Property] = c
	}
	return out
}

func TestCompile_Rows(t *testing.T) {
	t.Parallel()
	cols := rowsColumns(t, rowsRollupSchema)
	if c := cols["total_grams"]; c.Rows != "lines" || c.Value != "grams" || !c.Decimal {
		t.Errorf("total_grams = %+v", c)
	}
	if c := cols["line_count"]; c.Rows != "lines" || c.Func != metamodel.RollupCount {
		t.Errorf("line_count = %+v", c)
	}
}

func TestRowsValue(t *testing.T) {
	t.Parallel()
	cols := rowsColumns(t, rowsRollupSchema)
	val := []any{
		map[string]any{"grams": "200.5", "pieces": 2, "item": "flour"},
		map[string]any{"grams": "0.25", "item": "salt"},
		map[string]any{"item": "egg", "pieces": int64(3)},
	}
	tests := []struct {
		col    string
		val    any
		want   any
		wantOK bool
	}{
		{"line_count", val, int64(3), true},
		{"line_count", nil, int64(0), true},
		{"total_grams", val, "200.75", true},
		{"total_pieces", val, int64(5), true},
		{"total_grams", []any{map[string]any{"item": "x"}}, nil, false},
		{"total_grams", nil, nil, false},
		{"total_pieces", []any{map[string]any{"pieces": "1.5"}, map[string]any{"pieces": 1}}, int64(1), true},
		{"total_pieces", []any{map[string]any{"pieces": "9223372036854775807"}, map[string]any{"pieces": 1}},
			nil, false},
	}
	for _, tc := range tests {
		got, ok := cols[tc.col].RowsValue(tc.val)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("%s.RowsValue(%v) = %#v, %v; want %#v, %v", tc.col, tc.val, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestCompile_RowsRejects(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		replace [2]string
		want    string
	}{
		{"not a rows property", [2]string{"rows: lines, count", "rows: name, count"}, `is not a rows property`},
		{"count not integer", [2]string{"line_count: {type: integer", "line_count: {type: decimal"},
			"count needs type integer"},
		{"unknown field", [2]string{"sum: grams", "sum: kilos"}, `is not a field of rows`},
		{"field not numeric", [2]string{"sum: grams", "sum: item"}, "sum needs integer or decimal"},
		{"type mismatch", [2]string{"total_pieces: {type: integer", "total_pieces: {type: decimal"},
			"but the roll-up has type"},
		{"with along", [2]string{"rows: lines, count", "rows: lines, along: part_of, count"},
			"rows cannot be combined with along"},
		{"with siblings_before", [2]string{"rows: lines, count", "rows: lines, siblings_before: part_of, count"},
			"rows cannot be combined with siblings_before"},
		{"with condition", [2]string{"rows: lines, count", "rows: lines, condition: {x: 'true'}, count"},
			"rows cannot be combined with condition"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(rowsRollupSchema, tc.replace[0], tc.replace[1], 1)
			if src == rowsRollupSchema {
				t.Fatalf("replacement %q not found", tc.replace[0])
			}
			meta, err := metamodel.Parse([]byte(src))
			if err == nil {
				_, err = rollup.Compile(meta)
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}
