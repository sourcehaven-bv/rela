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
            qty: {type: integer}
            price: {type: decimal, scale: 2}
      servings: {type: decimal, scale: 1}
      count_servings: {type: integer}
      cost: {type: decimal, rollup: {rows: lines, sum: price, times: qty}}
      scaled: {type: decimal, rollup: {rows: lines, sum: price, times: [qty, grams], scale: servings}}
      pieces_x: {type: integer, rollup: {rows: lines, sum: pieces, times: qty, scale: count_servings}}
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
		got, ok := cols[tc.col].RowsValue(tc.val, nil)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("%s.RowsValue(%v) = %#v, %v; want %#v, %v", tc.col, tc.val, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestRowsValue_Weighted(t *testing.T) {
	t.Parallel()
	cols := rowsColumns(t, rowsRollupSchema)
	if c := cols["scaled"]; len(c.Weight.Times) != 2 || c.Weight.Scale != "servings" || !c.Decimal {
		t.Fatalf("scaled = %+v", c)
	}
	val := []any{
		map[string]any{"price": "2.50", "qty": 3, "grams": "0.5", "pieces": 2},
		map[string]any{"price": "0.10", "qty": 10, "grams": "1", "pieces": 4},
		map[string]any{"price": "9.99", "pieces": 1},
	}
	tests := []struct {
		name   string
		col    string
		val    any
		scale  any
		want   any
		wantOK bool
	}{
		{"qty times price", "cost", val, nil, "8.50", true},
		{"two times and scale", "scaled", val, "1.5", "7.1250", true},
		{"no scale value", "scaled", val, nil, nil, false},
		{"scale not a number", "scaled", val, "x", nil, false},
		{"integer product", "pieces_x", val, 2, int64(92), true},
		{"fractional integer scale", "pieces_x", val, "1.5", nil, false},
		{"no counted row", "cost", []any{map[string]any{"price": "1"}}, nil, nil, false},
		{"negative", "cost", []any{map[string]any{"price": "-1.25", "qty": 2}}, nil, "-2.50", true},
		{"scale past int64", "pieces_x",
			[]any{map[string]any{"pieces": "2147483648", "qty": "2147483648"}}, 4, nil, false},
		{"fractional integer cell", "cost", []any{map[string]any{"price": "1", "qty": "2.5"}}, nil, nil, false},
		{"zero scale", "pieces_x", val, 0, int64(0), true},
		{"negative scale", "pieces_x", val, -1, int64(-46), true},
		{"product past int64", "pieces_x",
			[]any{map[string]any{"pieces": "4294967296", "qty": "4294967296"}}, 1, nil, false},
	}
	for _, tc := range tests {
		got, ok := cols[tc.col].RowsValue(tc.val, tc.scale)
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
		{"times unknown", [2]string{"times: qty}", "times: nope}"}, `times "nope" is not a field of rows`},
		{"times not numeric", [2]string{"times: qty}", "times: item}"}, "times needs integer or decimal"},
		{"scale unknown", [2]string{"scale: servings}", "scale: nope}"}, `scale "nope" is not a property`},
		{"scale is a roll-up", [2]string{"scale: servings}", "scale: line_count}"}, "scale needs a stored property"},
		{"decimal product typed integer", [2]string{"cost: {type: decimal", "cost: {type: integer"},
			"but the roll-up has type"},
		{"times with count", [2]string{"rows: lines, count: true", "rows: lines, count: true, times: qty"},
			"times and scale need sum"},
		{"times without rows", [2]string{"rows: lines, count: true", "body_tasks: done, times: qty"},
			"times and scale are only valid with rows"},
		{"too many times", [2]string{"times: qty}", "times: [qty, grams, pieces, price]}"}, "at most 3"},
		{"times twice", [2]string{"times: qty}", "times: [qty, qty]}"}, `times names "qty" twice`},
		{"decimal scale typed integer", [2]string{"scale: count_servings}", "scale: servings}"},
			"but the roll-up has type"},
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
