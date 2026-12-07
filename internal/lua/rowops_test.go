package lua_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

func TestUpdateEntity_RowsOption(t *testing.T) {
	tests := []struct {
		name    string
		src     string
		want    map[string][]entity.RowOp
		wantErr string
	}{
		{
			name: "insert update remove",
			src: `rela.update_entity("TKT-1", nil, nil, {rows = {lines = {
				{op = "insert", before = "a", values = {qty = 2}},
				{op = "update", key = "a", values = {qty = rela.sync.EMPTY, note = "x"}},
				{op = "remove", key = "b"},
			}}})`,
			want: map[string][]entity.RowOp{"lines": {
				{Op: entity.RowInsert, Before: "a", Values: map[string]any{"qty": float64(2)}},
				{Op: entity.RowUpdate, Key: "a", Values: map[string]any{"qty": nil, "note": "x"}},
				{Op: entity.RowRemove, Key: "b"},
			}},
		},
		{
			name: "empty values table",
			src:  `rela.update_entity("TKT-1", nil, nil, {rows = {lines = {{op = "insert", values = {}}}}})`,
			want: map[string][]entity.RowOp{"lines": {{Op: entity.RowInsert, Values: map[string]any{}}}},
		},
		{
			name:    "unknown op field",
			src:     `rela.update_entity("TKT-1", nil, nil, {rows = {lines = {{op = "remove", kye = "a"}}}})`,
			wantErr: "invalid rows ops",
		},
		{
			name:    "empty op list",
			src:     `rela.update_entity("TKT-1", nil, nil, {rows = {lines = {}}})`,
			wantErr: "invalid rows ops",
		},
		{
			name:    "op list not a sequence",
			src:     `rela.update_entity("TKT-1", nil, nil, {rows = {lines = {x = {op = "remove", key = "a"}}}})`,
			wantErr: "want a list of ops",
		},
		{
			name:    "EMPTY outside values",
			src:     `rela.update_entity("TKT-1", nil, nil, {rows = {lines = {{op = "insert", before = rela.sync.EMPTY}}}})`,
			wantErr: "only allowed as a cell in values",
		},
		{
			name:    "rows not a table",
			src:     `rela.update_entity("TKT-1", nil, nil, {rows = "x"})`,
			wantErr: `option "rows" must be a table`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			deps, decl := newHistoryWorld(t)
			m := &patchingManager{}
			deps.EntityManager = m
			err := runAsAliceErr(t, decl, deps, tc.src)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				if len(m.patches) != 0 {
					t.Fatalf("wrote %d patches, want none", len(m.patches))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(m.patches) != 1 || !reflect.DeepEqual(m.patches[0].Rows, tc.want) {
				t.Fatalf("patches = %#v, want rows %#v", m.patches, tc.want)
			}
		})
	}
}
