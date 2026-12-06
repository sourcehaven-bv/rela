package syncmerge

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// rowsField types a rows property: each declared cell becomes a Field.
func rowsField(m *metamodel.Metamodel, f Field, pd *metamodel.PropertyDef) (Field, error) {
	if pd.Rows == nil {
		return f, fmt.Errorf("%w: rows field %q declares no rows block", ErrField, f.Name)
	}
	f.Kind = KindRows
	f.Cells = map[string]Field{}
	for name, cell := range pd.Rows.Fields {
		cf, err := fieldFor(m, name, &cell)
		if err != nil {
			return f, err
		}
		f.Cells[name] = cf
	}
	return f, nil
}

// canonicalRows coerces a rows value: a list of objects whose cells are
// declared and fit their type, and whose key, when present, is a valid
// string. Empty cells are dropped; an empty object is an empty list.
func canonicalRows(f Field, v any) (any, error) {
	items, ok := metamodel.RowsOf(v)
	if !ok {
		return nil, fmt.Errorf("%w: field %q: want a list of rows, got %T", ErrField, f.Name, v)
	}
	out := make([]any, 0, len(items))
	for i, row := range items {
		if row == nil {
			return nil, fmt.Errorf("%w: field %q: row %d is not an object", ErrField, f.Name, i+1)
		}
		c, err := canonicalRow(f, row, i+1)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func canonicalRow(f Field, row map[string]any, n int) (map[string]any, error) {
	out := map[string]any{}
	for name, v := range row {
		if name == metamodel.RowKeyField {
			k, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("%w: field %q: row %d key must be a string, got %T", ErrField, f.Name, n, v)
			}
			if !metamodel.ValidRowKey(k) {
				return nil, fmt.Errorf("%w: field %q: row %d has an invalid key", ErrField, f.Name, n)
			}
			out[name] = k
			continue
		}
		cf, declared := f.Cells[name]
		if !declared {
			return nil, fmt.Errorf("%w: field %q: row %d has undeclared cell %q", ErrField, f.Name, n, name)
		}
		if isEmpty(v) {
			continue
		}
		c, err := Canonical(cf, v)
		if err != nil {
			return nil, err
		}
		out[name] = c
	}
	return out, nil
}

// rowForm is a row's comparison form: its non-empty cells, key included,
// sorted by name. A cell that is not declared compares by its string form.
func rowForm(f Field, row map[string]any) string {
	names := make([]string, 0, len(row))
	for n, c := range row {
		if !isEmpty(c) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	var b strings.Builder
	for _, n := range names {
		var k string
		if cf, ok := f.Cells[n]; ok {
			k = key(cf, row[n])
		} else {
			k = "s:" + scalarString(row[n])
		}
		for _, part := range []string{n, k} {
			b.WriteString(strconv.Itoa(len(part)))
			b.WriteByte(':')
			b.WriteString(part)
		}
	}
	return b.String()
}

// rowsForms returns the comparison form of a rows value. Keyed rows (see
// [keyedRows]) are sorted, since a keyed list compares as a set; other rows
// keep their order. A value that is not a list has one form, its string.
func rowsForms(f Field, v any) []string {
	items, ok := metamodel.RowsOf(v)
	if !ok {
		return []string{"x:" + scalarString(v)}
	}
	forms := make([]string, len(items))
	for i, row := range items {
		if row == nil {
			forms[i] = "x:"
			continue
		}
		forms[i] = "r:" + rowForm(f, row)
	}
	if keyedRows(items) != nil {
		slices.Sort(forms)
		return append([]string{"keyed"}, forms...)
	}
	return append([]string{"ordered"}, forms...)
}

// keyedRows returns the rows by key, or nil when a row is not an object, has
// no valid key, or repeats a key. No rows is keyed.
func keyedRows(items []map[string]any) map[string]map[string]any {
	out := make(map[string]map[string]any, len(items))
	for _, row := range items {
		if row == nil {
			return nil
		}
		k, ok := row[metamodel.RowKeyField].(string)
		if !ok || !metamodel.ValidRowKey(k) {
			return nil
		}
		if _, dup := out[k]; dup {
			return nil
		}
		out[k] = row
	}
	return out
}

func rowsEqual(f Field, a, b any) bool { return slices.Equal(rowsForms(f, a), rowsForms(f, b)) }

func rowsDigestText(f Field, v any) string {
	var b strings.Builder
	b.WriteString("rows:")
	for _, s := range rowsForms(f, v) {
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte(':')
		b.WriteString(s)
	}
	return b.String()
}

// rowsMerge is the per-key outcome of a rows field.
type rowsMerge struct {
	local, remote []any
	conflicts     []Conflict
}

// rowSides is a row as rela keeps it and as the other system keeps it; nil
// is absent.
type rowSides struct{ local, remote map[string]any }

// mergeRows merges keyed rows per key. It returns false when a side is not
// a list of keyed rows, and the caller compares the whole value instead.
func mergeRows(f Field, base, ours, theirs any) (rowsMerge, bool) {
	var lists [3][]map[string]any
	var keyed [3]map[string]map[string]any
	for i, v := range []any{base, ours, theirs} {
		l, ok := metamodel.RowsOf(v)
		if !ok {
			return rowsMerge{}, false
		}
		lists[i], keyed[i] = l, keyedRows(l)
		if keyed[i] == nil {
			return rowsMerge{}, false
		}
	}
	bl, ol, tl := lists[0], lists[1], lists[2]
	b, o, t := keyed[0], keyed[1], keyed[2]
	var out rowsMerge
	decided := map[string]rowSides{}
	for _, k := range unionKeys(ol, tl, bl) {
		bv, ov, tv := b[k], o[k], t[k]
		same := func(x, y map[string]any) bool { return rowEqual(f, x, y) }
		switch {
		case same(ov, tv), same(bv, tv):
			decided[k] = rowSides{ov, ov}
		case same(bv, ov):
			decided[k] = rowSides{tv, tv}
		default:
			decided[k] = rowSides{ov, tv}
			out.conflicts = append(out.conflicts,
				Conflict{Field: f.Name, Row: k, Base: anyRow(bv), Ours: anyRow(ov), Theirs: anyRow(tv)})
		}
	}
	for _, k := range unionKeys(ol, tl) {
		if r := decided[k].local; r != nil {
			out.local = append(out.local, r)
		}
	}
	for _, k := range unionKeys(tl, ol) {
		if r := decided[k].remote; r != nil {
			out.remote = append(out.remote, r)
		}
	}
	return out, true
}

func rowEqual(f Field, a, b map[string]any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return rowForm(f, a) == rowForm(f, b)
}

func anyRow(r map[string]any) any {
	if r == nil {
		return nil
	}
	return r
}

// unionKeys lists the row keys of lists in order of first appearance.
func unionKeys(lists ...[]map[string]any) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range lists {
		for _, row := range l {
			k, _ := row[metamodel.RowKeyField].(string)
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}
