package syncmerge

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

const rowsSchema = `
version: "1.0"
entities:
  order:
    label: Order
    id_prefix: "O-"
    properties:
      lines:
        type: rows
        rows:
          max: 10
          fields:
            item: {type: string}
            qty: {type: integer}
`

func rowsFields(t *testing.T) []Field {
	t.Helper()
	m, err := metamodel.Parse([]byte(rowsSchema))
	if err != nil {
		t.Fatal(err)
	}
	fs, err := FieldsFor(m, "order", []string{"lines"})
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

func row(k, item string, qty int) map[string]any {
	r := map[string]any{"item": item, "qty": int64(qty)}
	if k != "" {
		r[metamodel.RowKeyField] = k
	}
	return r
}

func rows(rs ...map[string]any) []any {
	out := make([]any, len(rs))
	for i, r := range rs {
		out[i] = r
	}
	return out
}

func TestMerge_Rows(t *testing.T) {
	a, b, c := row("a", "apple", 1), row("b", "pear", 2), row("c", "fig", 3)
	a2, a3, b2 := row("a", "apple", 5), row("a", "apple", 9), row("b", "pear", 7)
	cases := []struct {
		name              string
		base, ours, their []any
		write, push       any
		conflictRows      []string
	}{
		{name: "theirs adds", base: rows(a), ours: rows(a), their: rows(a, b), write: rows(a, b)},
		{name: "ours adds", base: rows(a), ours: rows(a, b), their: rows(a), push: rows(a, b)},
		{name: "theirs edits", base: rows(a, b), ours: rows(a, b), their: rows(a2, b), write: rows(a2, b)},
		{name: "theirs removes", base: rows(a, b), ours: rows(a, b), their: rows(b), write: rows(b)},
		{name: "theirs removes last", base: rows(a), ours: rows(a), their: rows(), write: nil},
		{
			name: "different rows on each side", base: rows(a, b), ours: rows(a2, b), their: rows(a, b2),
			write: rows(a2, b2), push: rows(a2, b2),
		},
		{
			name: "same row edited on both sides", base: rows(a, b), ours: rows(a2, b), their: rows(a3, b2),
			write: rows(a2, b2), conflictRows: []string{"a"},
		},
		{
			name: "edited here, removed there", base: rows(a, b), ours: rows(a2, b), their: rows(b),
			conflictRows: []string{"a"},
		},
		{
			name: "removed here, edited there", base: rows(a, b), ours: rows(b), their: rows(a2, b),
			conflictRows: []string{"a"},
		},
		{
			name: "both add same key differently", base: rows(a), ours: rows(a, b), their: rows(a, b2),
			conflictRows: []string{"b"},
		},
		{name: "both add same row", base: rows(a), ours: rows(a, c), their: rows(a, c)},
		{name: "both remove same row", base: rows(a, b), ours: rows(a), their: rows(a)},
		{name: "reorder only", base: rows(a, b), ours: rows(a, b), their: rows(b, a)},
		{
			name: "keyless falls back to whole value", base: rows(row("", "x", 1)),
			ours: rows(row("", "x", 1)), their: rows(row("", "x", 2)), write: rows(row("", "x", 2)),
		},
		{
			name: "keyless both changed is one conflict", base: rows(row("", "x", 1)),
			ours: rows(row("", "x", 3)), their: rows(row("", "x", 2)), conflictRows: []string{""},
		},
		{
			name: "duplicate key falls back", base: rows(a), ours: rows(a, a2), their: rows(a, b),
			conflictRows: []string{""},
		},
	}
	fs := rowsFields(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := State{Properties: props("lines", tc.base)}
			res, err := Merge(fs, &base, State{Properties: props("lines", tc.ours)},
				Theirs{Properties: props("lines", tc.their)})
			if err != nil {
				t.Fatal(err)
			}
			checkSide(t, "write", res.Write, tc.write)
			checkSide(t, "push", res.Push, tc.push)
			var got []string
			for _, c := range res.Conflicts {
				got = append(got, c.Row)
			}
			if !reflect.DeepEqual(got, tc.conflictRows) {
				t.Errorf("conflict rows = %q, want %q", got, tc.conflictRows)
			}
		})
	}
}

func checkSide(t *testing.T, side string, m map[string]any, want any) {
	t.Helper()
	got, ok := m["lines"]
	if want == nil {
		if ok && got != nil {
			t.Errorf("%s = %v, want none", side, got)
		}
		return
	}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, want %v", side, got, want)
	}
}

func TestMerge_RowsClearedResult(t *testing.T) {
	a := row("a", "apple", 1)
	base := State{Properties: props("lines", rows(a))}
	res, err := Merge(rowsFields(t), &base, State{Properties: props("lines", rows(a))},
		Theirs{Properties: props("lines", Empty)})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := res.Write["lines"]; !ok || v != nil {
		t.Errorf("write = %v, %v; want a clear", v, ok)
	}
}

func TestMerge_RowsConflictSides(t *testing.T) {
	a, a2 := row("a", "apple", 1), row("a", "apple", 2)
	base := State{Properties: props("lines", rows(a))}
	res, err := Merge(rowsFields(t), &base, State{Properties: props("lines", rows(a2))},
		Theirs{Properties: props("lines", rows())})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Conflicts) != 1 {
		t.Fatalf("conflicts = %v", res.Conflicts)
	}
	c := res.Conflicts[0]
	if c.Field != "lines" || c.Row != "a" || c.Theirs != nil ||
		!reflect.DeepEqual(c.Base, a) || !reflect.DeepEqual(c.Ours, a2) {

		t.Errorf("conflict = %+v", c)
	}
}

func TestMerge_RowsNoBase(t *testing.T) {
	res, err := Merge(rowsFields(t), nil, State{Properties: props("lines", rows(row("a", "x", 1)))},
		Theirs{Properties: props("lines", rows(row("b", "y", 1)))})
	if err != nil {
		t.Fatal(err)
	}
	if !res.BaseUnknown || len(res.Conflicts) != 1 || res.Conflicts[0].Row != "" {
		t.Errorf("res = %+v", res)
	}
}

func TestCanonical_Rows(t *testing.T) {
	f := rowsFields(t)[0]
	got, err := Canonical(f, []any{map[string]any{"key": "k1", "item": "x", "qty": "3", "unused": nil}})
	if err == nil {
		t.Fatalf("undeclared empty cell accepted: %v", got)
	}
	got, err = Canonical(f, []any{map[string]any{"key": "k1", "item": "x", "qty": "3"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := rows(row("k1", "x", 3)); !reflect.DeepEqual(got, want) {
		t.Errorf("canonical = %v, want %v", got, want)
	}
	bad := []struct {
		name string
		v    any
	}{
		{"not a list", "x"},
		{"row not an object", []any{"x"}},
		{"undeclared cell", []any{map[string]any{"color": "red"}}},
		{"bad key", []any{map[string]any{"key": "a/b"}}},
		{"key not a string", []any{map[string]any{"key": 3.0}}},
		{"bad cell type", []any{map[string]any{"qty": "many"}}},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Canonical(f, tc.v); !errors.Is(err, ErrField) {
				t.Errorf("err = %v, want ErrField", err)
			}
		})
	}
}

func TestEqualDigest_Rows(t *testing.T) {
	f := rowsFields(t)[0]
	a, b := row("a", "x", 1), row("b", "y", 2)
	cases := []struct {
		name string
		x, y any
		eq   bool
	}{
		{"keyed reorder", rows(a, b), rows(b, a), true},
		{"qty form", rows(a), []any{map[string]any{"key": "a", "item": "x", "qty": "1"}}, true},
		{"edited", rows(a), rows(row("a", "x", 2)), false},
		{"keyless reorder", rows(row("", "x", 1), row("", "y", 1)), rows(row("", "y", 1), row("", "x", 1)), false},
		{"keyed vs keyless", rows(a), rows(row("", "x", 1)), false},
		{"empty", rows(), nil, true},
		{"empty object is no rows", rows(), map[string]any{}, true},
		{"typed row slice", rows(a), []map[string]any{a}, true},
		{"two non-lists", "x", "y", false},
		{"non-list vs rows", "x", rows(a), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Equal(f, tc.x, tc.y); got != tc.eq {
				t.Errorf("Equal = %v", got)
			}
			if got := Digest(f, tc.x) == Digest(f, tc.y); got != tc.eq {
				t.Errorf("digests equal = %v", got)
			}
		})
	}
}

func TestMerge_RowsMalformedSides(t *testing.T) {
	a := row("a", "apple", 1)
	cases := []struct {
		name          string
		ours, theirs  any
		wantWrite     bool
		wantPush      bool
		wantConflicts int
	}{
		{name: "theirs empty Lua table removes", ours: rows(a), theirs: map[string]any{}, wantWrite: true},
		{name: "ours not a list is a whole-value conflict", ours: "junk", theirs: rows(a, row("b", "x", 1)), wantConflicts: 1},
		{name: "ours typed slice merges", ours: []map[string]any{a}, theirs: rows(a, row("b", "x", 1)), wantWrite: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := State{Properties: props("lines", rows(a))}
			res, err := Merge(rowsFields(t), &base, State{Properties: props("lines", tc.ours)},
				Theirs{Properties: props("lines", tc.theirs)})
			if err != nil {
				t.Fatal(err)
			}
			_, w := res.Write["lines"]
			_, p := res.Push["lines"]
			if w != tc.wantWrite || p != tc.wantPush || len(res.Conflicts) != tc.wantConflicts {
				t.Errorf("write=%v push=%v conflicts=%v", res.Write, res.Push, res.Conflicts)
			}
		})
	}
}

func TestMerge_RowsWorstCaseBounded(t *testing.T) {
	n := metamodel.RowsMaxLimit
	base, ours, theirs := make([]any, n), make([]any, n), make([]any, n)
	for i := range n {
		k := fmt.Sprintf("k%d", i)
		base[i] = row(k, "x", 1)
		ours[i] = row(k, "x", 2)
		theirs[i] = row(fmt.Sprintf("t%d", i), "y", 3)
	}
	start := time.Now()
	res, err := Merge(rowsFields(t), &State{Properties: props("lines", base)},
		State{Properties: props("lines", ours)}, Theirs{Properties: props("lines", theirs)})
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("merge of %d rows took %v", n, d)
	}
	if len(res.Conflicts) != n {
		t.Errorf("conflicts = %d, want %d", len(res.Conflicts), n)
	}
	if w, _ := res.Write["lines"].([]any); len(w) > 2*n {
		t.Errorf("write holds %d rows, more than both inputs", len(w))
	}
}
