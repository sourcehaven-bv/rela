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

// Config that would load but read the wrong rows, or none, is refused.
func TestValidateQueriesRefusesUnworkable(t *testing.T) {
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"task": {Properties: map[string]metamodel.PropertyDef{"status": {Type: "string"}}},
			"goal": {},
		},
		Relations: map[string]metamodel.RelationDef{
			"blocks": {From: []string{"task"}, To: []string{"task"}},
			"serves": {From: []string{"task"}, To: []string{"goal"}},
			"owns":   {From: []string{"goal"}, To: []string{"goal"}},
		},
	}
	eq := func(v string) FilterConfig { return FilterConfig{Property: "status", Operator: "=", Value: v} }
	anchor := func(rel string, dir Direction) Query {
		return Query{EntityType: "task", Anchors: []QueryAnchor{{Relation: rel, Direction: dir}}}
	}
	for want, q := range map[string]Query{
		"value is required":                {EntityType: "task", Filters: []FilterConfig{eq("")}},
		`a second "==" filter on "status"`: {EntityType: "task", Filters: []FilterConfig{eq("a"), {Property: "status", Operator: "==", Value: "b"}}},
		`unknown property "created_at"`:    {EntityType: "task", Sort: []SortSpec{{Property: "created_at"}}},
		`invalid direction "down"`:         {EntityType: "task", Sort: []SortSpec{{Property: "status", Direction: "down"}}},
		"both":                             anchor("blocks", ""),
		`no incoming side on "task"`:       anchor("serves", DirectionIncoming),
		`"owns" has no outgoing side`:      anchor("owns", ""),
	} {
		got := validateQueries(&Config{Queries: map[string]Query{"q": q}}, meta)
		if len(got) != 1 || !strings.Contains(got[0], want) {
			t.Errorf("errors = %q, want one with %q", got, want)
		}
	}
	for _, q := range []Query{
		anchor("blocks", DirectionIncoming), anchor("serves", ""),
		{EntityType: "task", Sort: []SortSpec{{Property: "modified", Direction: "desc"}, {Property: "id"}}},
	} {
		if got := validateQueries(&Config{Queries: map[string]Query{"q": q}}, meta); len(got) != 0 {
			t.Errorf("%+v: errors = %q, want none", q, got)
		}
	}
}
