package dataentryconfig

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestValidateQueriesRefuses(t *testing.T) {
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{
		"task": {Properties: map[string]metamodel.PropertyDef{"status": {Type: "string"}}},
	}}
	cfg := &Config{Queries: map[string]Query{
		"open": {
			EntityType: "task",
			Filters: []FilterConfig{
				{Property: "status", Operator: "in", Value: "a,b"},
				{Property: "status", Operator: "=~", Value: "a"},
			},
			Params: map[string]QueryParam{"a": {Property: "status"}, "b": {Property: "status"}},
		},
	}}
	got := validateQueries(cfg, meta)
	if len(got) != 2 {
		t.Fatalf("errors = %q, want 2", got)
	}
	for i, want := range []string{`filters[1]: invalid operator "=~"`, `params[b]: param "a" already filters "status"`} {
		if !strings.Contains(got[i], want) {
			t.Errorf("error %d = %q, want %q", i, got[i], want)
		}
	}
}
