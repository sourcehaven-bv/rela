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

// TestSettleQuery pins what a query reads after load: a set of one becomes
// entity_type and an anchor gets its direction.
func TestSettleQuery(t *testing.T) {
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"a": {Properties: map[string]metamodel.PropertyDef{"status": {Type: "string"}, "n": {Type: "integer"}}},
			"b": {Properties: map[string]metamodel.PropertyDef{"status": {Type: "string"}, "n": {Type: "string"}}},
			"c": {},
		},
		Relations: map[string]metamodel.RelationDef{
			"serves":  {From: []string{"a", "b"}, To: []string{"c"}},
			"differs": {From: []string{"a"}, To: []string{"b"}},
			"one":     {From: []string{"a"}, To: []string{"c"}},
		},
	}
	many := make([]string, maxQueryTypes+1)
	for i := range many {
		many[i] = string(rune('a' + i))
		if _, ok := meta.Entities[many[i]]; !ok {
			meta.Entities[many[i]] = metamodel.EntityDef{}
		}
	}
	load := func(q Query) (Query, []string) {
		cfg := &Config{Queries: map[string]Query{"q": q}}
		errs := validateQueries(cfg, meta)
		return cfg.Queries["q"], errs
	}

	q, errs := load(Query{EntityTypes: []string{"a", "b"}, Facets: []string{"status"}, Sort: []SortSpec{{Property: "modified"}},
		Anchors: []QueryAnchor{{Relation: "serves"}}})
	if len(errs) > 0 || !q.IsMultiType() || q.Anchors[0].Direction != DirectionOutgoing {
		t.Errorf("several types = %+v, %q", q, errs)
	}
	if q, errs = load(Query{EntityTypes: []string{"a"}}); len(errs) > 0 || q.EntityType != "a" || q.EntityTypes != nil {
		t.Errorf("one type = %+v, %q", q, errs)
	}

	if q, errs = load(Query{EntityTypes: many[:maxQueryTypes]}); len(errs) > 0 || len(q.EntityTypes) != 20 {
		t.Errorf("twenty types = %+v, %q", q, errs)
	}

	types := []string{"a", "b"}
	for want, q := range map[string]Query{
		"sets both":                       {EntityType: "a", EntityTypes: types},
		`names "a" more than once`:        {EntityTypes: []string{"a", "a"}},
		"entity_types is empty":           {EntityTypes: []string{}},
		"gives 21 types":                  {EntityTypes: many},
		`unknown entity type "x"`:         {EntityTypes: []string{"a", "x"}},
		`property "n" differs`:            {EntityTypes: types, Facets: []string{"n"}},
		`params[p]: property "n" differs`: {EntityTypes: types, Params: map[string]QueryParam{"p": {Property: "n"}}},
		`"status" is not declared on c`:   {EntityTypes: []string{"a", "c"}, Sort: []SortSpec{{Property: "status"}}},
		`unknown query_scope "s" on "a"`:  {EntityTypes: types, QueryScope: "s"},
		"not all on one side":             {EntityTypes: types, Anchors: []QueryAnchor{{Relation: "differs"}}},
		`no outgoing side on "b"`:         {EntityTypes: types, Anchors: []QueryAnchor{{Relation: "one", Direction: "outgoing"}}},
	} {
		if _, errs := load(q); len(errs) != 1 || !strings.Contains(errs[0], want) {
			t.Errorf("errors = %q, want one with %q", errs, want)
		}
	}
}
