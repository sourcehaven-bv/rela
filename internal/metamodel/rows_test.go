package metamodel_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

const rowsSchema = `version: "1.0"
entities:
  recipe:
    label: Recipe
    id_prefix: "REC-"
    properties:
      name: {type: string}
      PROP
relations:
  uses:
    from: [recipe]
    to: [recipe]
    properties:
      RELPROP
`

const linesProp = `lines:
        type: rows
        rows:
          max: 3
          fields:
            qty: {type: decimal, scale: 3}
            unit: {type: enum, values: [g, ml, pcs]}
            item: {type: string, required: true}
            day: {type: date}`

func parseRows(t *testing.T, prop, relProp string) (*metamodel.Metamodel, error) {
	t.Helper()
	if relProp == "" {
		relProp = "note: {type: string}"
	}
	s := strings.Replace(rowsSchema, "PROP", prop, 1)
	return metamodel.Parse([]byte(strings.Replace(s, "RELPROP", relProp, 1)))
}

func TestRowsSchema(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prop    string
		relProp string
		want    string // "" means the schema loads
	}{
		{"loads", linesProp, "", ""},
		{"no rows block", `lines: {type: rows}`, "", "needs a 'rows' block"},
		{"rows on other type", `lines: {type: string, rows: {max: 1, fields: {a: {type: string}}}}`, "",
			"only valid on type \"rows\""},
		{"max zero", `lines: {type: rows, rows: {max: 0, fields: {a: {type: string}}}}`, "", "rows.max must be"},
		{"max too large", `lines: {type: rows, rows: {max: 1001, fields: {a: {type: string}}}}`, "", "rows.max must be"},
		{"no fields", `lines: {type: rows, rows: {max: 2}}`, "", "at least one field"},
		{"reserved key", `lines: {type: rows, rows: {max: 2, fields: {key: {type: string}}}}`, "", "\"key\" is reserved"},
		{"bad field name", `lines: {type: rows, rows: {max: 2, fields: {Qty: {type: string}}}}`, "", "field name"},
		{"nested rows", `lines: {type: rows, rows: {max: 2, fields: {sub: {type: rows}}}}`, "", "is not allowed"},
		{"file field", `lines: {type: rows, rows: {max: 2, fields: {f: {type: file}}}}`, "", "is not allowed"},
		{"list field", `lines: {type: rows, rows: {max: 2, fields: {a: {type: string, list: true}}}}`, "",
			"not supported on record fields"},
		{"unique", `lines: {type: rows, unique: true, rows: {max: 2, fields: {a: {type: string}}}}`, "",
			"takes only label"},
		{"on a relation", "note: {type: string}", `lines: {type: rows, rows: {max: 2, fields: {a: {type: string}}}}`,
			"only supported on entity properties"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseRows(t, tc.prop, tc.relProp)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Parse: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Parse error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestRowsValue(t *testing.T) {
	t.Parallel()
	m, err := parseRows(t, linesProp, "")
	if err != nil {
		t.Fatal(err)
	}
	row := func(kv ...any) map[string]any {
		out := map[string]any{}
		for i := 0; i < len(kv); i += 2 {
			out[kv[i].(string)] = kv[i+1]
		}
		return out
	}
	tests := []struct {
		name string
		val  any
		want metamodel.ValidationErrorType // "" means valid
		msg  string
		ptr  string
	}{
		{"valid", []any{row("item", "flour", "qty", "200", "unit", "g"), row("item", "egg", "qty", 2)}, "", "", ""},
		{"empty list", []any{}, "", "", ""},
		{"empty Lua table", map[string]any{}, "", "", ""},
		{"exactly max", []any{row("item", "a"), row("item", "b"), row("item", "c")}, "", "", ""},
		{"yaml date cell", []any{row("item", "a", "day", time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))}, "", "", ""},
		{"not a list", "flour, eggs", metamodel.ValidationErrorRowsShape, "list of rows", ""},
		{"over max", []any{row("item", "a"), row("item", "b"), row("item", "c"), row("item", "d")},
			metamodel.ValidationErrorRowsShape, "at most 3", ""},
		{"row not an object", []any{"flour"}, metamodel.ValidationErrorRowsShape, "Row 1 must be an object", "/0"},
		{"unknown field", []any{row("item", "a", "shade", "red")}, metamodel.ValidationErrorRowsShape,
			"unknown field \"shade\"", "/0"},
		{"nested cell", []any{row("item", []any{"a"})}, metamodel.ValidationErrorRowsShape, "single value", "/0/item"},
		{"nested typed cell", []any{row("item", []map[string]any{{"a": 1}})}, metamodel.ValidationErrorRowsShape,
			"single value", "/0/item"},
		{"generic map row", []any{map[any]any{"item": "a"}}, "", "", ""},
		{"non-string key row", []any{map[any]any{1: "a"}}, metamodel.ValidationErrorRowsShape, "Row 1 must be", "/0"},
		{"missing required", []any{row("qty", "1")}, metamodel.ValidationErrorRequired, "Row 1: item is required", "/0/item"},
		{"bad enum cell", []any{row("item", "a", "unit", "kg")}, metamodel.ValidationErrorInvalidValue, "Row 1: unit", "/0/unit"},
		{"keyed rows", []any{row("key", "a-1", "item", "a"), row("key", "B_2", "item", "b")}, "", "", ""},
		{"duplicate key", []any{row("key", "a", "item", "a"), row("key", "a", "item", "b")},
			metamodel.ValidationErrorRowsShape, "repeats key", "/1/key"},
		{"empty key", []any{row("key", "", "item", "a")}, metamodel.ValidationErrorRowsShape, "key must be", "/0/key"},
		{"key with markup", []any{row("key", "<b>", "item", "a")}, metamodel.ValidationErrorRowsShape,
			"key must be", "/0/key"},
		{"numeric key", []any{row("key", 1, "item", "a")}, metamodel.ValidationErrorRowsShape, "key must be", "/0/key"},
		{"too long key", []any{row("key", strings.Repeat("k", 65), "item", "a")}, metamodel.ValidationErrorRowsShape,
			"key must be", "/0/key"},
		{"bad decimal scale", []any{row("item", "a", "qty", "1.2345")}, metamodel.ValidationErrorInvalidValue,
			"Row 1: qty", "/0/qty"},
	}
	v := metamodel.NewValidator(m)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			errs := v.ValidateEntity("REC-1", "recipe", map[string]any{"lines": tc.val})
			if tc.want == "" {
				if len(errs) != 0 {
					t.Fatalf("errors = %v, want none", errs)
				}
				return
			}
			if len(errs) != 1 || errs[0].Type != tc.want || !strings.Contains(errs[0].Message, tc.msg) ||
				errs[0].Property != "lines" {

				t.Fatalf("errors = %+v, want one %s on lines containing %q", errs, tc.want, tc.msg)
			}
			if got := errs[0].RowPointer(); got != tc.ptr {
				t.Fatalf("RowPointer = %q, want %q", got, tc.ptr)
			}
		})
	}
}

// A structure error must refuse the write, so `max` bounds the stored value.
func TestRowsShapeErrorIsHard(t *testing.T) {
	t.Parallel()
	shape := &metamodel.ValidationError{Type: metamodel.ValidationErrorRowsShape}
	if shape.IsSoft() {
		t.Fatal("ValidationErrorRowsShape is soft, want hard")
	}
}

func TestCanonicalRows(t *testing.T) {
	t.Parallel()
	m, err := parseRows(t, linesProp, "")
	if err != nil {
		t.Fatal(err)
	}
	def, _ := m.GetEntityDef("recipe")
	got := metamodel.CanonicalRows(def.Properties["lines"], []any{map[string]any{
		"item": "a", "qty": 2.5, "day": time.Date(2026, 1, 2, 0, 0, 0, 0, time.FixedZone("CET", 3600)),
	}})
	rows, ok := got.([]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("CanonicalRows = %#v", got)
	}
	r := rows[0].(map[string]any)
	if r["qty"] != "2.5" || r["day"] != "2026-01-02" || r["item"] != "a" {
		t.Fatalf("row = %#v, want qty \"2.5\" and day \"2026-01-02\"", r)
	}
	if got := metamodel.CanonicalRows(def.Properties["lines"], "text"); got != "text" {
		t.Fatalf("CanonicalRows(text) = %#v, want it unchanged", got)
	}
}

func TestRowsShapeCompare(t *testing.T) {
	t.Parallel()
	from, err := parseRows(t, linesProp, "")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		prop string
		kind string
		tier metamodel.ShapeTier
	}{
		{"field removed", strings.Replace(linesProp, "\n            day: {type: date}", "", 1),
			"property_rows_field_removed", metamodel.TierMigration},
		{"max lowered", strings.Replace(linesProp, "max: 3", "max: 2", 1),
			"property_rows_max_lowered", metamodel.TierMigration},
		{"max raised", strings.Replace(linesProp, "max: 3", "max: 9", 1),
			"property_rows_max_raised", metamodel.TierAdditive},
		{"field type changed", strings.Replace(linesProp, "day: {type: date}", "day: {type: string}", 1),
			"property_type_changed", metamodel.TierMigration},
		{"optional field added", linesProp + "\n            note: {type: string}",
			"property_rows_field_added", metamodel.TierAdditive},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			to, err := parseRows(t, tc.prop, "")
			if err != nil {
				t.Fatal(err)
			}
			report := metamodel.CompareShapes(metamodel.NewShapeProjection(from), metamodel.NewShapeProjection(to))
			for _, d := range report.Deltas {
				if d.Kind == tc.kind && d.Tier == tc.tier {
					return
				}
			}
			t.Fatalf("deltas = %+v, want %s at tier %v", report.Deltas, tc.kind, tc.tier)
		})
	}
}

func TestRowPointerEscapes(t *testing.T) {
	t.Parallel()
	e := &metamodel.ValidationError{Row: 3, RowField: "a/b~c"}
	if got := e.RowPointer(); got != "/2/a~1b~0c" {
		t.Fatalf("RowPointer = %q", got)
	}
}

func TestRowRefsSchema(t *testing.T) {
	t.Parallel()
	const base = `version: "1.0"
entities:
  recipe:
    label: Recipe
    id_prefix: "REC-"
    properties:
      lines:
        type: rows
        rows:
          max: 3
          fields:
            item: {type: string}
            qty: {type: integer}
          refs:
            REFS
      other:
        type: rows
        rows:
          max: 3
          fields:
            item: {type: string}
          refs: {item: uses}
  ingredient:
    label: Ingredient
    id_prefix: "ING-"
    properties: {name: {type: string}}
  tool:
    label: Tool
    id_prefix: "T-"
    properties: {name: {type: string}}
relations:
  uses:
    from: [recipe]
    to: [ingredient]
  multi:
    from: [recipe]
    to: [ingredient, tool]
  back:
    from: [ingredient]
    to: [recipe]
  owns:
    from: [recipe]
    to: [ingredient]
    owning: true
`
	tests := []struct {
		name, refs, want string
	}{
		{"loads", "{item: uses}", "already derived by recipe.lines"},
		{"unknown field", "{nope: uses}", "not a declared field"},
		{"non-string field", "{qty: uses}", "must have type string"},
		{"unknown relation", "{item: nope}", "unknown relation"},
		{"wrong from", "{item: back}", "does not lead from"},
		{"several targets", "{item: multi}", "exactly one entity type"},
		{"owning", "{item: owns}", "must be a plain edge"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := metamodel.Parse([]byte(strings.Replace(base, "REFS", tc.refs, 1)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
	ok := strings.Replace(strings.Replace(base, "REFS", "{item: uses}", 1), "refs: {item: uses}", "", 1)
	m, err := metamodel.Parse([]byte(ok))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	refs := m.RowRefsOf("recipe")
	if len(refs) != 1 || refs[0].Property != "lines" || refs[0].Target != "ingredient" || refs[0].Relation != "uses" {
		t.Fatalf("RowRefsOf = %+v", refs)
	}
	got := metamodel.RowRefTargets(
		[]any{map[string]any{"item": "A"}, map[string]any{"item": "A"}, map[string]any{"item": ""},
			map[string]any{"item": 3}, map[string]any{"item": "B"}}, []string{"item"})
	if strings.Join(got, ",") != "A,B" {
		t.Fatalf("RowRefTargets = %v", got)
	}
}
