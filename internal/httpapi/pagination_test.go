package httpapi

import (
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
