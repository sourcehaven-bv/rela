package httpapi

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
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

func servedAll() func(context.Context, string) (bool, error) {
	return func(context.Context, string) (bool, error) { return true, nil }
}

func TestExpandNamedQuery(t *testing.T) {
	in := url.Values{
		"query_id": {"open_tasks"}, "p.status": {"a", "b"}, "p.overdue": {"true"},
		"p.mine": {"true"}, "via": {"0"}, "context": {"PRJ-1"}, "page": {"2"},
	}
	out, empty, err := expandNamedQuery(context.Background(), namedQueryCfg(), "task", in, servedAll())
	if err != nil || empty {
		t.Fatalf("expand: %v, empty %v", err, empty)
	}
	want := map[string]string{
		"filter[status][ne]": "done", "filter[status][in]": "a,b", "query_mark": "overdue",
		"query_scope": "mine", "filter[part_of]": "PRJ-1", "sort": "-due", "page": "2", "query_id": "open_tasks",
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

func TestExpandNamedQueryRefuses(t *testing.T) {
	cases := map[string]url.Values{
		"undeclared filter": {"query_id": {"open_tasks"}, "filter[secret][lt]": {"5"}},
		"undeclared param":  {"query_id": {"open_tasks"}, "p.nope": {"x"}},
		"list_id":           {"query_id": {"open_tasks"}, "list_id": {"x"}},
		"sort off facets":   {"query_id": {"open_tasks"}, "sort": {"secret"}},
		"bad anchor":        {"query_id": {"open_tasks"}, "via": {"3"}, "context": {"X"}},
		"mark not boolean":  {"query_id": {"open_tasks"}, "p.overdue": {"maybe"}},
		"group off facets":  {"query_id": {"open_tasks"}, "group_by": {"secret"}},
	}
	for name, in := range cases {
		_, _, err := expandNamedQuery(context.Background(), namedQueryCfg(), "task", in, servedAll())
		if !errors.Is(err, errQueryParam) {
			t.Errorf("%s: err = %v, want errQueryParam", name, err)
		}
	}
	_, _, err := expandNamedQuery(context.Background(), namedQueryCfg(), "other", url.Values{"query_id": {"open_tasks"}},
		servedAll())
	if !errors.Is(err, errUnknownQuery) {
		t.Errorf("wrong type: err = %v, want errUnknownQuery", err)
	}
}

func TestExpandNamedQueryHiddenContextIsEmpty(t *testing.T) {
	in := url.Values{"query_id": {"open_tasks"}, "via": {"0"}, "context": {"SECRET-1"}}
	hidden := func(context.Context, string) (bool, error) { return false, nil }
	_, empty, err := expandNamedQuery(context.Background(), namedQueryCfg(), "task", in, hidden)
	if err != nil || !empty {
		t.Fatalf("err %v, empty %v; want no error and empty", err, empty)
	}
}
