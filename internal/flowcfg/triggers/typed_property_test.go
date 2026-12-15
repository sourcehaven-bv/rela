package triggers_test

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
)

// TestPropertyTrigger_NonStringValues: `on.property` sees a change to an
// integer, decimal, boolean or list value, and `from:`/`becomes:` written
// as YAML scalars match those values. A number written back as a float64
// is not a change.
func TestPropertyTrigger_NonStringValues(t *testing.T) {
	engine := newEngine(t, `
entities:
  meter:
    label: Meter
    id_prefix: "M-"
    properties:
      n: {type: integer}
      d: {type: decimal}
      ds: {type: decimal, list: true}
      ns: {type: integer, list: true}
      rs: {type: rows, rows: {max: 5, fields: {price: {type: decimal}}}}
      ok: {type: boolean}
      tags: {type: string, list: true}
`, `
triggers:
  n-any:
    on: {entity: meter, property: n}
    outputs: [{script: {file: n-any.lua}}]
  n-becomes:
    on: {entity: meter, property: n, becomes: 5}
    outputs: [{script: {file: n-becomes.lua}}]
  n-from:
    on: {entity: meter, property: n, from: 3}
    outputs: [{script: {file: n-from.lua}}]
  d-becomes:
    on: {entity: meter, property: d, becomes: 2.5}
    outputs: [{script: {file: d-becomes.lua}}]
  n-quoted:
    on: {entity: meter, property: n, becomes: "5"}
    outputs: [{script: {file: n-quoted.lua}}]
  n-word:
    on: {entity: meter, property: n, becomes: five}
    outputs: [{script: {file: n-word.lua}}]
  ok-one:
    on: {entity: meter, property: ok, becomes: 1}
    outputs: [{script: {file: ok-one.lua}}]
  ok-becomes:
    on: {entity: meter, property: ok, becomes: true}
    outputs: [{script: {file: ok-becomes.lua}}]
  big-becomes:
    on: {entity: meter, property: n, becomes: 9007199254740993}
    outputs: [{script: {file: big-becomes.lua}}]
  n-exp:
    on: {entity: meter, property: n, becomes: 1e999999}
    outputs: [{script: {file: n-exp.lua}}]
  tags-becomes:
    on: {entity: meter, property: tags, becomes: '["a", "b"]'}
    outputs: [{script: {file: tags-becomes.lua}}]
  ds-any:
    on: {entity: meter, property: ds}
    outputs: [{script: {file: ds-any.lua}}]
  ns-any:
    on: {entity: meter, property: ns}
    outputs: [{script: {file: ns-any.lua}}]
  rs-any:
    on: {entity: meter, property: rs}
    outputs: [{script: {file: rs-any.lua}}]
  tags-any:
    on: {entity: meter, property: tags}
    outputs: [{script: {file: tags-any.lua}}]
`)
	meter := func(props map[string]any) *entity.Entity {
		e := entity.New("M-1", "meter")
		maps.Copy(e.Properties, props)
		return e
	}
	update := func(before, after map[string]any) []string {
		res := engine.Process(context.Background(), triggers.Event{
			Type: triggers.EventEntityUpdated, Entity: meter(after), OldEntity: meter(before),
		})
		var out []string
		for _, l := range res.LuaToExecute {
			out = append(out, l.FilePath)
		}
		slices.Sort(out)
		return out
	}
	tests := []struct {
		name          string
		before, after map[string]any
		want          []string
	}{
		{"integer change", map[string]any{"n": 1}, map[string]any{"n": 2}, []string{"n-any.lua"}},
		{"integer becomes", map[string]any{"n": 1}, map[string]any{"n": float64(5)},
			[]string{"n-any.lua", "n-becomes.lua", "n-quoted.lua"}},
		{"integer from", map[string]any{"n": int64(3)}, map[string]any{"n": 4},
			[]string{"n-any.lua", "n-from.lua"}},
		{"absent to set", nil, map[string]any{"n": 5}, []string{"n-any.lua", "n-becomes.lua", "n-quoted.lua"}},
		{"set to absent", map[string]any{"n": 3}, nil, []string{"n-any.lua", "n-from.lua"}},
		{"unchanged number as float64", map[string]any{"n": int64(5)}, map[string]any{"n": 5.0}, nil},
		{"decimal becomes", map[string]any{"d": 1.5}, map[string]any{"d": 2.5}, []string{"d-becomes.lua"}},
		{"decimal unchanged", map[string]any{"d": 2.5}, map[string]any{"d": 2.5}, nil},
		{"decimal text becomes", map[string]any{"d": "1.5"}, map[string]any{"d": "2.50"}, []string{"d-becomes.lua"}},
		{"decimal text rewritten", map[string]any{"d": "12.50"}, map[string]any{"d": "12.5"}, nil},
		{"decimal text as float64", map[string]any{"d": "12.5"}, map[string]any{"d": 12.5}, nil},
		{"decimal list rewritten", map[string]any{"ds": []any{"12.50", "3"}}, map[string]any{"ds": []any{"12.5", "3.0"}}, nil},
		{"decimal list as float64", map[string]any{"ds": []string{"12.50"}}, map[string]any{"ds": []any{12.5}}, nil},
		{"decimal list element change", map[string]any{"ds": []any{"12.50", "3"}}, map[string]any{"ds": []any{"12.5", "4"}},
			[]string{"ds-any.lua"}},
		{"decimal list reordered", map[string]any{"ds": []any{"1", "2"}}, map[string]any{"ds": []any{"2", "1"}},
			[]string{"ds-any.lua"}},
		{"decimal list longer", map[string]any{"ds": []any{"1"}}, map[string]any{"ds": []any{"1.0", "1.0"}},
			[]string{"ds-any.lua"}},
		{"decimal list shorter", map[string]any{"ds": []any{"1", "2"}}, map[string]any{"ds": []any{"1.0"}},
			[]string{"ds-any.lua"}},
		{"decimal list same malformed element", map[string]any{"ds": []any{"x", "1.0"}},
			map[string]any{"ds": []any{"x", "1"}}, nil},
		{"decimal list other malformed element", map[string]any{"ds": []any{"x"}}, map[string]any{"ds": []any{"y"}},
			[]string{"ds-any.lua"}},
		{"decimal list to one value", map[string]any{"ds": []any{"1"}}, map[string]any{"ds": "1"},
			[]string{"ds-any.lua"}},
		{"integer list as float64", map[string]any{"ns": []any{int64(5)}}, map[string]any{"ns": []any{5.0}}, nil},
		{"integer list change", map[string]any{"ns": []any{5}}, map[string]any{"ns": []any{6}}, []string{"ns-any.lua"}},
		{"decimal in rows compares as text", map[string]any{"rs": []any{map[string]any{"price": "12.50"}}},
			map[string]any{"rs": []any{map[string]any{"price": "12.5"}}}, []string{"rs-any.lua"}},
		{"decimal list set", nil, map[string]any{"ds": []any{"1"}}, []string{"ds-any.lua"}},
		{"large integer exact", map[string]any{"n": int64(1)}, map[string]any{"n": int64(9007199254740993)},
			[]string{"big-becomes.lua", "n-any.lua"}},
		{"large integer off by one", map[string]any{"n": int64(1)}, map[string]any{"n": int64(9007199254740992)},
			[]string{"n-any.lua"}},
		{"boolean becomes", map[string]any{"ok": false}, map[string]any{"ok": true}, []string{"ok-becomes.lua"}},
		{"boolean other way", map[string]any{"ok": true}, map[string]any{"ok": false}, nil},
		{"list change", map[string]any{"tags": []any{"a"}}, map[string]any{"tags": []any{"a", "b"}},
			[]string{"tags-any.lua", "tags-becomes.lua"}},
		{"list other value", map[string]any{"tags": []any{"a"}}, map[string]any{"tags": []any{"c"}},
			[]string{"tags-any.lua"}},
		{"empty string is unset", nil, map[string]any{"n": ""}, nil},
		{"word against integer", map[string]any{"n": 1}, map[string]any{"n": 7}, []string{"n-any.lua"}},
		{"huge exponent", map[string]any{"n": 1}, map[string]any{"n": 1e300}, []string{"n-any.lua"}},
		{"map in integer property", map[string]any{"n": 1}, map[string]any{"n": map[string]any{"x": 5}},
			[]string{"n-any.lua"}},
		{"empty list is unset", nil, map[string]any{"tags": []any{}}, nil},
		{"list unchanged", map[string]any{"tags": []any{"a"}}, map[string]any{"tags": []string{"a"}}, nil},
		{"string number is not 5", map[string]any{"n": 1}, map[string]any{"n": "5x"}, []string{"n-any.lua"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := update(tc.before, tc.after); !slices.Equal(got, tc.want) {
				t.Errorf("fired %v, want %v", got, tc.want)
			}
		})
	}
}
