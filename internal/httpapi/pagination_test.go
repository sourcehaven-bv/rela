package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

var linkTarget = regexp.MustCompile(`<([^>]*)>; rel="([a-z]+)"`)

// pageLinks returns the targets of the Link header of rec by relation.
func pageLinks(rec *httptest.ResponseRecorder) map[string]string {
	out := map[string]string{}
	for _, m := range linkTarget.FindAllStringSubmatch(rec.Header().Get("Link"), -1) {
		out[m[2]] = m[1]
	}
	return out
}

// pagedApp serves the rows of queryRowsApp, and lists over them, through the
// router without access control.
func pagedApp(t *testing.T) http.Handler {
	t.Helper()
	st := memstore.New()
	seeded := newQueryRowsApp(t, st)
	seeded.seedTasks()
	seeded.seedIssues()
	cfg := &Config{Queries: queryRowsQueries(), Lists: map[string]dataentryconfig.List{
		"tasks": {EntityType: "task", Condition: "entity.status ~= 'done'"},
		"both":  {ListTypes: dataentryconfig.ListTypes{EntityTypes: []string{"task", "issue"}}},
	}}
	app := newAppFromParts(cfg, queryRowsMeta(), newFixture(), appbuildtest.WithStore(st))
	wireRealViewConditions(t, app)
	return uiRouter(app)
}

func getPage(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, http.NoBody))
	return rec
}

// TestPaginationLinks_KeepTheSelection pins that each link of a page repeats
// the request with another page: rel=next gives what the same request with
// page=2 gives, and the link stays on the path the client asked.
func TestPaginationLinks_KeepTheSelection(t *testing.T) {
	h := pagedApp(t)
	for _, target := range []string{
		"/api/v1/_queries/work/rows?p.status=hot&per_page=1",
		"/api/v1/_queries/work/rows?per_page=1&sort=-title&via=0&context=PRJ-1",
		"/api/v1/_queries/work/rows?p.status=hot&p.status=open&per_page=1",
		"/api/v1/_queries/work_task/rows?p.status=hot&per_page=1",
		"/api/v1/_queries/all_task/rows?per_page=1&via=0&context=PRJ-1",
		"/api/v1/_queries/all/rows?per_page=1&q=Alpha",
		"/api/v1/_lists/both/rows?filter%5Bstatus%5D=hot&per_page=1",
		"/api/v1/_lists/tasks/rows?per_page=1&sort=-title",
		"/api/v1/tasks?filter%5Bstatus%5D=hot&per_page=1",
		"/api/v1/tasks?list_id=tasks&per_page=1&sort=title",
		"/api/v1/tasks?query_id=work_task&p.hot=true&per_page=1",
	} {
		t.Run(target, func(t *testing.T) {
			first := getPage(t, h, target)
			require.Equal(t, http.StatusOK, first.Code, first.Body.String())
			links := pageLinks(first)
			require.Contains(t, links, "next")
			asked, err := url.Parse(target)
			require.NoError(t, err)
			for rel, link := range links {
				got, err := url.Parse(link)
				require.NoError(t, err)
				require.Equal(t, asked.Path, got.Path, rel)
				want, have := asked.Query(), got.Query()
				want.Del("page")
				have.Del("page")
				require.Equal(t, want, have, rel)
			}
			second := getPage(t, h, target+"&page=2")
			require.Equal(t, http.StatusOK, second.Code)
			require.Equal(t, second.Body.String(), getPage(t, h, links["next"]).Body.String())
			require.NotEqual(t, first.Body.String(), second.Body.String())
		})
	}
}

// TestPagination_RefusesAPageThatOverflows pins that a page whose offset does
// not fit an integer is a 400 on every paged route, on the store path and on
// the Go path.
func TestPagination_RefusesAPageThatOverflows(t *testing.T) {
	h := pagedApp(t)
	for _, page := range []string{"9223372036854775807", "4611686018427387905", "99999999999999999999999"} {
		for _, path := range []string{
			"tasks?sort=modified", "tasks?sort=title", "tasks?query_id=recent_task",
			"_lists/both/rows?sort=title", "_lists/tasks/rows?sort=title",
			"_queries/all/rows?sort=title", "_queries/all_task/rows?sort=title", "_queries/recent_task/rows?sort=title",
		} {
			rec := getPage(t, h, fmt.Sprintf("/api/v1/%s&per_page=2&page=%s", path, page))
			require.Equal(t, http.StatusBadRequest, rec.Code, "%s page %s: %s", path, page, rec.Body)
			require.Contains(t, rec.Body.String(), "invalid_page")
		}
	}
	rec := getPage(t, h, "/api/v1/tasks?sort=modified&per_page=2&page=4611686018427387903")
	require.Equal(t, http.StatusOK, rec.Code, "the deepest page that fits is empty: %s", rec.Body)
}

// TestParseSortParam_RepeatedProperty pins that a later key on a property is
// left out, because rows that reach it are equal on that property.
func TestParseSortParam_RepeatedProperty(t *testing.T) {
	specs := parseSortParam(url.Values{"sort": {"-title,status,title,-status, title"}})
	require.Len(t, specs, 2)
	require.Equal(t, "title", specs[0].Property)
	require.True(t, specs[0].IsDescending())
	require.Equal(t, "status", specs[1].Property)
	require.False(t, specs[1].IsDescending())
}

// TestListSort_IsBounded pins that a list read refuses more sort keys than
// rela sorts on, and that repeats do not count.
func TestListSort_IsBounded(t *testing.T) {
	h := pagedApp(t)
	keys := make([]string, maxSortKeys)
	for i := range keys {
		keys[i] = fmt.Sprintf("k%d", i)
	}
	for _, path := range []string{"tasks?sort=", "_lists/tasks/rows?sort="} {
		atLimit := path + strings.Join(keys, ",")
		rec := getPage(t, h, "/api/v1/"+atLimit+strings.Repeat(",k0", 2000))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		rec = getPage(t, h, "/api/v1/"+atLimit+",one_more")
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	}
}

// TestQuerySort_RepeatedProperty pins that a query whose own sort repeats a
// property works, also when a client sends that sort back with query_id, and
// that the first key wins.
func TestQuerySort_RepeatedProperty(t *testing.T) {
	st := memstore.New()
	seeded := newQueryRowsApp(t, st)
	seeded.seedTasks()
	seeded.seedIssues()
	queries := queryRowsQueries()
	for _, id := range []string{"all", "all_task"} {
		q := queries[id]
		q.Sort = []dataentryconfig.SortSpec{{Property: "status"}, {Property: "title"}, {Property: "status", Direction: "desc"}}
		queries[id] = q
	}
	app := newAppFromParts(&Config{Queries: queries}, queryRowsMeta(), newFixture(), appbuildtest.WithStore(st))
	wireRealViewConditions(t, app)
	h := uiRouter(app)
	for _, path := range []string{"tasks?query_id=all_task", "_queries/all_task/rows?x", "_queries/all/rows?x"} {
		path = strings.TrimSuffix(path, "x")
		once := getPage(t, h, "/api/v1/"+path+"&sort=status,title")
		require.Equal(t, http.StatusOK, once.Code, once.Body.String())
		for _, sort := range []string{"", "&sort=status,title,-status", "&sort=status,-status,title,status"} {
			rec := getPage(t, h, "/api/v1/"+path+sort)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, once.Body.String(), rec.Body.String(), path+sort)
		}
	}
}

// TestPaginationLinks_LeavesOutALongHeader pins that a Link header is at most
// maxLinkHeader bytes, and that the body still holds the paging facts.
func TestPaginationLinks_LeavesOutALongHeader(t *testing.T) {
	h := pagedApp(t)
	for path, param := range map[string]string{
		"tasks?": "filter[status][ne]=", "_lists/both/rows?": "filter[status][ne]=",
		"_lists/tasks/rows?": "filter[status][ne]=",
		"_queries/all/rows?": "comment_counts=", "_queries/all_task/rows?": "comment_counts=",
	} {
		target := func(n int) string {
			return "/api/v1/" + path + "sort=title&per_page=1&page=2&" + param + strings.Repeat("x", n)
		}
		short := getPage(t, h, target(0))
		require.Equal(t, http.StatusOK, short.Code, short.Body.String())
		require.Len(t, pageLinks(short), 4)
		fits := (maxLinkHeader - len(short.Header().Get("Link"))) / 4

		under := getPage(t, h, target(fits))
		require.Equal(t, http.StatusOK, under.Code, under.Body.String())
		require.LessOrEqual(t, len(under.Header().Get("Link")), maxLinkHeader)
		require.Greater(t, len(under.Header().Get("Link")), maxLinkHeader-4)

		over := getPage(t, h, target(fits+1))
		require.Equal(t, http.StatusOK, over.Code, over.Body.String())
		require.NotContains(t, over.Header(), "Link")
		var body struct {
			Meta struct {
				Total   int  `json:"total"`
				Page    int  `json:"page"`
				PerPage int  `json:"per_page"`
				HasMore bool `json:"has_more"`
			} `json:"meta"`
		}
		require.NoError(t, json.Unmarshal(over.Body.Bytes(), &body))
		require.Greater(t, body.Meta.Total, 2)
		require.Equal(t, 2, body.Meta.Page)
		require.Equal(t, 1, body.Meta.PerPage)
		require.True(t, body.Meta.HasMore)
		require.NotEmpty(t, over.Header().Get("X-Total-Count"))
	}
}

// TestListReads_RefuseAnUnusableQuery pins that each route that reads a list
// answers 400 for a query string it cannot parse, for a value that is not valid
// text, and for a search text over the limits. None of them drops the part.
func TestListReads_RefuseAnUnusableQuery(t *testing.T) {
	h := pagedApp(t)
	words := make([]string, search.MaxTerms+1)
	for i := range words {
		words[i] = fmt.Sprintf("w%d", i)
	}
	tooMany := strings.Join(words, "+")
	position := func(scope string) string {
		return "_position?id=TASK-1&scope=" + url.QueryEscape(scope)
	}
	for _, target := range []string{
		"tasks?filter[status]=%00", "tasks?filter[status]=%ff", "tasks?filter[status][contains]=a%00",
		"tasks?filter[status]=hot;x=1", "tasks?filter[status]=%zz", "tasks?q=%00", "tasks?q=" + tooMany,
		"tasks?query_id=all_task&q=" + tooMany,
		"_lists/tasks/rows?filter[status]=%00", "_lists/both/rows?filter[status]=%ff",
		"_lists/both/rows?filter[status]=hot;x=1", "_lists/both/rows?q=" + tooMany,
		"_queries/all/rows?q=" + tooMany, "_queries/all_task/rows?q=" + tooMany,
		"_search?q=%00", "_search?q=%ff", "_search?q=a;b", "_search?q=" + tooMany, "_search?q=%22a+%00%22",
		position(`{"source":"list","type":"task","filters":{"filter[status]":"\u0000"}}`),
		position(`{"source":"search","q":"` + strings.ReplaceAll(tooMany, "+", " ") + `"}`),
	} {
		rec := getPage(t, h, "/api/v1/"+target)
		require.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", target, rec.Body)
	}
	rec := getPage(t, h, "/api/v1/_search?q="+strings.Join(words[1:], "+"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = getPage(t, h, "/api/v1/_search?q="+tooMany)
	require.Contains(t, rec.Body.String(), "invalid_search")
	require.Contains(t, rec.Body.String(), "more than 50 different words")
}
