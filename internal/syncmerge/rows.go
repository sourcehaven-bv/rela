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
// declared and fit their type, and whose key, when present, is valid.
// Empty cells are dropped.
func canonicalRows(f Field, v any) (any, error) {
	items, ok := asList(v)
	if !ok {
		return nil, fmt.Errorf("%w: field %q: want a list of rows, got %T", ErrField, f.Name, v)
	}
	out := make([]any, 0, len(items))
	for i, it := range items {
		row, ok := it.(map[string]any)
		if !ok {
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
			if !ok || !metamodel.ValidRowKey(k) {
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
func rowForm(f Field, v any) string {
	row, ok := v.(map[string]any)
	if !ok {
		return "x:" + scalarString(v)
	}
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

// rowsForms returns the forms of a rows value and whether it is keyed: every
// row has a valid key and no key repeats. Keyed forms are sorted, since a
// keyed list compares as a set; an unkeyed list keeps its order.
func rowsForms(f Field, v any) ([]string, bool) {
	items, _ := asList(v)
	keys := keyedRows(items)
	forms := make([]string, len(items))
	for i, it := range items {
		forms[i] = rowForm(f, it)
	}
	if keys != nil {
		slices.Sort(forms)
	}
	return forms, keys != nil
}

// keyedRows returns the rows by key, or nil when a row has no valid key or a
// key repeats. No rows is keyed.
func keyedRows(items []any) map[string]map[string]any {
	out := make(map[string]map[string]any, len(items))
	for _, it := range items {
		row, ok := it.(map[string]any)
		if !ok {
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

func rowsEqual(f Field, a, b any) bool {
	fa, ka := rowsForms(f, a)
	fb, kb := rowsForms(f, b)
	return ka == kb && slices.Equal(fa, fb)
}

func rowsDigestText(f Field, v any) string {
	forms, keyed := rowsForms(f, v)
	var b strings.Builder
	if keyed {
		b.WriteString("rk:")
	} else {
		b.WriteString("ro:")
	}
	for _, s := range forms {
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
// keyed, and the caller compares the whole value instead.
func mergeRows(f Field, base, ours, theirs any) (rowsMerge, bool) {
	bl, _ := asList(base)
	ol, _ := asList(ours)
	tl, _ := asList(theirs)
	b, o, t := keyedRows(bl), keyedRows(ol), keyedRows(tl)
	if b == nil || o == nil || t == nil {
		return rowsMerge{}, false
	}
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
func unionKeys(lists ...[]any) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range lists {
		for _, it := range l {
			k, _ := it.(map[string]any)[metamodel.RowKeyField].(string)
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}
