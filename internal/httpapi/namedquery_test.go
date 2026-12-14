package httpapi

import (
	"errors"
	"net/url"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

func namedQueryCfg() *dataentryconfig.Config {
	return &dataentryconfig.Config{Queries: map[string]dataentryconfig.Query{
		"open_tasks": {
			EntityType: "task",
			Filters:    []dataentryconfig.FilterConfig{{Property: "status", Operator: "!=", Value: "done"}},
			Sort:       []dataentryconfig.SortSpec{{Property: "due", Direction: "desc"}},
			Marks:      map[string]string{"overdue": "entity.due < today()"},
			Params: map[string]dataentryconfig.QueryParam{
				"status":  {Property: "status"},
				"overdue": {Mark: "overdue"},
				"mine":    {QueryScope: "mine"},
			},
			Facets:  []string{"status"},
			Anchors: []dataentryconfig.QueryAnchor{{Relation: "part_of"}},
		},
	}}
}

func TestExpandNamedQuery(t *testing.T) {
	in := url.Values{
		"query_id": {"open_tasks"}, "p.status": {"a", "b"}, "p.overdue": {"true"},
		"p.mine": {"true"}, "via": {"0"}, "context": {"PRJ-1"}, "page": {"2"},
	}
	out, err := expandNamedQuery(namedQueryCfg(), "task", in)
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	want := map[string]string{
		"filter[status][ne]": "done", "filter[status][in][]": "a", "query_mark": "overdue",
		"query_scope": "mine", "via": "0", "context": "PRJ-1", "sort": "-due", "page": "2", "query_id": "open_tasks",
	}
	for k, v := range want {
		if got := out.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if len(out) != len(want) {
		t.Errorf("got %d params %v, want %d", len(out), out, len(want))
	}
}

// A param narrows the query: the query's own `in` filter on the property
// stays.
func TestExpandNamedQueryKeepsStaticIn(t *testing.T) {
	cfg := namedQueryCfg()
	q := cfg.Queries["open_tasks"]
	q.Filters = []dataentryconfig.FilterConfig{{Property: "status", Operator: "in", Value: "a,b"}}
	cfg.Queries["open_tasks"] = q
	out, err := expandNamedQuery(cfg, "task", url.Values{"query_id": {"open_tasks"}, "p.status": {"b", "c"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Get("filter[status][in]") != "a,b" || len(out["filter[status][in][]"]) != 2 {
		t.Errorf("filters = %v", out)
	}
	rows := []*entity.Entity{}
	for _, s := range []string{"a", "b", "c"} {
		rows = append(rows, &entity.Entity{ID: s, Properties: map[string]any{"status": s}})
	}
	got, err := applyV1Filters(rows, gatedListQuery{params: out})
	if err != nil || len(got) != 1 || got[0].ID != "b" {
		t.Errorf("rows = %v, %v; want b only", got, err)
	}
}

func TestExpandNamedQueryRefuses(t *testing.T) {
	cases := map[string]url.Values{
		"undeclared filter": {"query_id": {"open_tasks"}, "filter[secret][lt]": {"5"}},
		"undeclared param":  {"query_id": {"open_tasks"}, "p.nope": {"x"}},
		"list_id":           {"query_id": {"open_tasks"}, "list_id": {"x"}},
		"sort off facets":   {"query_id": {"open_tasks"}, "sort": {"secret"}},
		"bad anchor":        {"query_id": {"open_tasks"}, "via": {"3"}, "context": {"X"}},
		"anchor no context": {"query_id": {"open_tasks"}, "via": {"0"}},
		"two contexts":      {"query_id": {"open_tasks"}, "via": {"0"}, "context": {"A", "B"}},
		"mark not boolean":  {"query_id": {"open_tasks"}, "p.overdue": {"maybe"}},
		"group off facets":  {"query_id": {"open_tasks"}, "group_by": {"secret"}},
	}
	for name, in := range cases {
		_, err := expandNamedQuery(namedQueryCfg(), "task", in)
		if !errors.Is(err, errQueryParam) {
			t.Errorf("%s: err = %v, want errQueryParam", name, err)
		}
	}
	_, err := expandNamedQuery(namedQueryCfg(), "other", url.Values{"query_id": {"open_tasks"}})
	if !errors.Is(err, errUnknownQuery) {
		t.Errorf("wrong type: err = %v, want errUnknownQuery", err)
	}
}
