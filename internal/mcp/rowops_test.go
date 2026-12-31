package mcp

import (
	"context"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

func makeRowsServer(t *testing.T) *Server {
	t.Helper()
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{
		"order": {Label: "Order", IDPrefix: "ORD", Properties: map[string]metamodel.PropertyDef{
			"title": {Type: "string"},
			"lines": {Type: metamodel.PropertyTypeRows, Rows: &metamodel.RowsDef{Max: 10,
				Fields: map[string]metamodel.PropertyDef{"item": {Type: "string"}, "qty": {Type: "integer"}}}},
		}},
	}}
	st := memstore.New()
	e := &entity.Entity{ID: "ORD-1", Type: "order", Properties: map[string]any{
		"title": "o",
		"lines": []any{
			map[string]any{"key": "a", "item": "nail", "qty": 1},
			map[string]any{"key": "b", "item": "screw", "qty": 2},
		},
	}}
	if err := st.CreateEntity(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	srv := &Server{logger: slog.New(slog.DiscardHandler)}
	setDeps(srv, newTestDeps(t, meta, st))
	return srv
}

func TestHandleUpdateEntity_Rows(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		args     map[string]any
		wantErr  string
		wantKeys []string
		wantQty  map[string]float64
		title    string
	}{
		{
			name: "update one row",
			args: map[string]any{"rows": map[string]any{"lines": []any{
				map[string]any{"op": "update", "key": "b", "values": map[string]any{"qty": 5}},
			}}},
			wantKeys: []string{"a", "b"}, wantQty: map[string]float64{"a": 1, "b": 5}, title: "o",
		},
		{
			name: "remove and insert as JSON string, with a property",
			args: map[string]any{
				"properties": map[string]any{"title": "p"},
				"rows":       `{"lines":[{"op":"remove","key":"a"},{"op":"insert","key":"c","values":{"item":"bolt","qty":3}}]}`,
			},
			wantKeys: []string{"b", "c"}, wantQty: map[string]float64{"b": 2, "c": 3}, title: "p",
		},
		{
			name:    "unknown key",
			args:    map[string]any{"rows": map[string]any{"lines": []any{map[string]any{"op": "remove", "key": "zz"}}}},
			wantErr: "row operation cannot apply",
		},
		{
			name:    "not a rows property",
			args:    map[string]any{"rows": map[string]any{"title": []any{map[string]any{"op": "remove", "key": "a"}}}},
			wantErr: "not a rows property",
		},
		{
			name:    "malformed op",
			args:    map[string]any{"rows": map[string]any{"lines": []any{map[string]any{"op": "remove", "kye": "a"}}}},
			wantErr: "invalid rows ops",
		},
		{
			name: "same property in rows and properties",
			args: map[string]any{
				"properties": map[string]any{"lines": []any{}},
				"rows":       map[string]any{"lines": []any{map[string]any{"op": "remove", "key": "a"}}},
			},
			wantErr: "also set or unset",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := makeRowsServer(t)
			tc.args["id"] = "ORD-1"
			result, err := s.handleUpdateEntity(context.Background(), makeToolRequest(tc.args))
			if err != nil {
				t.Fatal(err)
			}
			text := getResultText(t, result)
			if tc.wantErr != "" {
				if !result.IsError || !strings.Contains(text, tc.wantErr) {
					t.Fatalf("result = %q, want error containing %q", text, tc.wantErr)
				}
				return
			}
			if result.IsError {
				t.Fatalf("unexpected error: %s", text)
			}
			got, _ := s.deps().Reads.Store.Resolve(context.Background(), "ORD-1")
			rows, _ := metamodel.RowsOf(got.Properties["lines"])
			var keys []string
			for _, r := range rows {
				k, _ := r["key"].(string)
				keys = append(keys, k)
				if q := toFloat(r["qty"]); q != tc.wantQty[k] {
					t.Errorf("row %s qty = %v, want %v", k, r["qty"], tc.wantQty[k])
				}
			}
			if !reflect.DeepEqual(keys, tc.wantKeys) {
				t.Errorf("keys = %v, want %v", keys, tc.wantKeys)
			}
			if got.Properties["title"] != tc.title {
				t.Errorf("title = %v, want %v", got.Properties["title"], tc.title)
			}
		})
	}
}

func toFloat(v any) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case float64:
		return n
	}
	return -1
}
