package filter

import (
	"fmt"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// TestMatchList pins the list-matching contract directly. matchList is the
// reference implementation the rest of the codebase is expected to agree with
// (see internal/httpapi propertyElements, added for BUG-AMK38R), but it had
// no direct test — the bug it would have caught shipped in a second copy.
func TestMatchList(t *testing.T) {
	m := &metamodel.Metamodel{}
	propDef := &metamodel.PropertyDef{Type: metamodel.PropertyTypeString}

	// Each case runs twice: once with a []string property and once with the
	// []any shape YAML frontmatter actually decodes to. They must agree — a
	// divergence there is invisible in production, since only the decoder
	// decides which one a given entity carries.
	tests := []struct {
		name  string
		list  []string
		op    Operator
		value string
		want  bool
	}{
		{"equal matches first element", []string{"a", "b"}, OpEqual, "a", true},
		{"equal matches later element", []string{"a", "b"}, OpEqual, "b", true},
		{"equal no element matches", []string{"a", "b"}, OpEqual, "c", false},
		{"equal does not match joined form", []string{"a", "b"}, OpEqual, "a b", false},
		{"not-equal false when an element matches", []string{"a", "b"}, OpNotEqual, "a", false},
		{"not-equal true when none match", []string{"a", "b"}, OpNotEqual, "c", true},
		{"single element list behaves like scalar", []string{"solo"}, OpEqual, "solo", true},
	}

	for _, tc := range tests {
		anyList := make([]any, len(tc.list))
		for i, s := range tc.list {
			anyList[i] = s
		}
		shapes := map[string]any{"[]string": tc.list, "[]any": anyList}

		for shape, prop := range shapes {
			t.Run(tc.name+"/"+shape, func(t *testing.T) {
				rec := Record{Properties: map[string]any{"tags": prop}}
				f := &Filter{Property: "tags", Operator: tc.op, Value: tc.value}
				got, err := Match(rec, f, propDef, m)
				if err != nil {
					t.Fatalf("Match returned error: %v", err)
				}
				if got != tc.want {
					t.Errorf("%s %v %s %q: got %v, want %v", shape, tc.list, tc.op, tc.value, got, tc.want)
				}
			})
		}
	}
}

// TestMatchList_ElementTypes pins that each element compares by the declared
// type, whether it is stored as a typed value or as text.
func TestMatchList_ElementTypes(t *testing.T) {
	m := &metamodel.Metamodel{Types: map[string]metamodel.CustomType{"level": {Values: []string{"low", "high"}}}}
	day := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		typ                string
		values             []any
		match, other, over string
	}{
		{metamodel.PropertyTypeInteger, []any{5, "5"}, "5", "6", "v>4"},
		{metamodel.PropertyTypeDecimal, []any{2.5, "2.50"}, "2.5", "2.6", "v>2.4"},
		{metamodel.PropertyTypeBoolean, []any{true, "true"}, "true", "false", ""},
		{metamodel.PropertyTypeDate, []any{day, "2026-01-31"}, "2026-01-31", "2026-02-01", "v>2026-01-30"},
		{metamodel.PropertyTypeString, []any{"red"}, "red", "blue", "v=r*"},
		{metamodel.PropertyTypeEnum, []any{"red"}, "red", "blue", "v=~^r"},
		{"level", []any{"low"}, "low", "high", "v=l*"},
	} {
		for _, value := range tc.values {
			for expr, want := range map[string]bool{
				"v=" + tc.match: true, "v!=" + tc.match: false,
				"v=" + tc.other: false, "v!=" + tc.other: true,
				"v=": false, "v!=": true, tc.over: true,
			} {
				if expr == "" {
					continue
				}
				t.Run(fmt.Sprintf("%s/%T/%s", tc.typ, value, expr), func(t *testing.T) {
					def := &metamodel.PropertyDef{Type: tc.typ, List: true, Values: []string{"red", "blue"}}
					assertListMatch(t, m, def, []any{value}, expr, want)
				})
			}
		}
	}
}

// TestMatchList_Malformed pins that a malformed element matches nothing on a
// list property and is an error on a property declared as one value.
func TestMatchList_Malformed(t *testing.T) {
	m := &metamodel.Metamodel{}
	list := &metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger, List: true}
	one := &metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger}
	assertListMatch(t, m, list, []any{"x", 5}, "v=5", true)
	assertListMatch(t, m, list, []any{"x"}, "v=5", false)
	assertListMatch(t, m, list, []any{"x"}, "v!=5", true)
	assertListMatch(t, m, one, []any{5000}, "v>1000", true)

	for _, tc := range []struct {
		def  *metamodel.PropertyDef
		expr string
	}{{one, "v=5"}, {list, "v=abc"}, {list, "v=~5"}} {
		f, err := Parse(tc.expr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Match(Record{Properties: map[string]any{"v": []any{"x"}}}, f, tc.def, m); err == nil {
			t.Errorf("%s on list=%v: want an error", tc.expr, tc.def.List)
		}
	}
}

// TestCheckClause_List pins that a value no element can equal is refused when
// the schema loads, and that a date variable is not.
func TestCheckClause_List(t *testing.T) {
	m := &metamodel.Metamodel{}
	for _, tc := range []struct {
		typ, expr string
		ok        bool
	}{
		{metamodel.PropertyTypeInteger, "v=5", true},
		{metamodel.PropertyTypeInteger, "v=abc", false},
		{metamodel.PropertyTypeInteger, "v!=", true},
		{metamodel.PropertyTypeBoolean, "v=maybe", false},
		{metamodel.PropertyTypeDate, "v<$today", true},
		{metamodel.PropertyTypeDate, "v<soon", false},
		{metamodel.PropertyTypeString, "v=r*", true},
	} {
		f, err := Parse(tc.expr)
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckClause(f, &metamodel.PropertyDef{Type: tc.typ, List: true}, m); (err == nil) != tc.ok {
			t.Errorf("CheckClause(%s on a list of %s) = %v, want ok %v", tc.expr, tc.typ, err, tc.ok)
		}
	}
}

func assertListMatch(
	t *testing.T, m *metamodel.Metamodel, def *metamodel.PropertyDef, list []any, expr string, want bool,
) {
	t.Helper()
	f, err := Parse(expr)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Match(Record{Properties: map[string]any{"v": list}}, f, def, m)
	if err != nil || got != want {
		t.Errorf("%v %s = %v, %v; want %v", list, expr, got, err, want)
	}
}
