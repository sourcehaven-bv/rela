package httpapi

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/relresolve"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// queryRowsStores opens an empty store per backend. The build-tagged files
// add SQLite and PostgreSQL, so the ACL tests run on each backend of the
// build.
var queryRowsStores = map[string]func(t *testing.T) store.Store{
	"memory": func(*testing.T) store.Store { return memstore.New() },
}

// queryRowsACL has one role per way to see less: a type without a read grant,
// rows granted one by one, rows granted by a condition, a property hidden on
// one type, and a context type without a read grant.
const queryRowsACL = `
roles:
  admin: {read: ["*"]}
  taskreader: {read: [task, project]}
  rowreader: {read: [task, project]}
  issuereader: {read: [issue]}
  noteless:
    read: [task, issue, project]
    visible:
      issue: [{field: title}, {field: status}]
  contextless: {read: [task, issue]}
  personreader: {read: [task, project, person]}
  staff:
    read:
      - task
      - issue
      - project
      - {type: person, when: "entity.status == 'public'"}
  openreader:
    read:
      - project
      - {type: task, when: "entity.status == 'open'"}
      - {type: issue, when: "entity.status == 'open'"}
assignments:
  admin: admin
  taskreader: taskreader
  rowreader: rowreader
  noteless: noteless
  contextless: contextless
  openreader: openreader
  staff: staff
  personreader: personreader
role_relations:
  viewer-of: {confers: issuereader}
`

func queryRowsMeta() *metamodel.Metamodel {
	row := func(label, prefix string) metamodel.EntityDef {
		return metamodel.EntityDef{
			Label: label, IDPrefix: prefix,
			Properties: map[string]metamodel.PropertyDef{
				"title": {Type: "string", Required: true}, "status": {Type: "string"}, "note": {Type: "string"},
			},
			PropertyOrder: []string{"title", "status", "note"},
		}
	}
	task := row("Task", "TASK-")
	task.Properties["effort"] = metamodel.PropertyDef{Type: "string"}
	named := func(label, prefix string) metamodel.EntityDef {
		return metamodel.EntityDef{
			Label: label, IDPrefix: prefix, PropertyOrder: []string{"title"},
			Properties: map[string]metamodel.PropertyDef{"title": {Type: "string", Required: true}},
		}
	}
	person := named("Person", "PER-")
	person.Properties["status"] = metamodel.PropertyDef{Type: "string"}
	return &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"task": task, "issue": row("Issue", "ISS-"),
			"project": named("Project", "PRJ-"), "person": person,
		},
		Relations: map[string]metamodel.RelationDef{
			"belongs": {
				Label: "belongs", From: []string{"task", "issue"}, To: []string{"project"},
				Orderable: metamodel.OrderableIncoming,
			},
			"viewer-of": {Label: "viewer of", From: []string{"person"}, To: []string{"issue"}},
			"assigned":  {Label: "assigned", From: []string{"person"}, To: []string{"task", "issue"}},
		},
	}
}

// queryRowsQueries gives each query over both types a twin per type, with the
// same content: <name>_task and <name>_issue.
func queryRowsQueries() map[string]dataentryconfig.Query {
	byTitle := []dataentryconfig.SortSpec{{Property: "title"}}
	out := map[string]dataentryconfig.Query{}
	for name, q := range map[string]dataentryconfig.Query{
		"all": {Sort: byTitle},
		"work": {
			Where: "entity.status ~= 'done'", Sort: byTitle, Facets: []string{"status", "note"},
			Marks: map[string]string{"hot": "entity.status == 'hot'"},
			Params: map[string]dataentryconfig.QueryParam{
				"status": {Property: "status"}, "note": {Property: "note"}, "hot": {Mark: "hot"},
			},
		},
		"recent":  {Sort: []dataentryconfig.SortSpec{{Property: "modified", Direction: "desc"}}},
		"by_note": {Sort: []dataentryconfig.SortSpec{{Property: "note"}}},
		"plain":   {},
	} {
		q.Anchors = []dataentryconfig.QueryAnchor{{Relation: "belongs", Direction: dataentryconfig.DirectionOutgoing}}
		q.Params = maps.Clone(q.Params)
		if q.Params == nil {
			q.Params = map[string]dataentryconfig.QueryParam{}
		}
		q.Params["who"] = dataentryconfig.QueryParam{Relation: "assigned", Direction: dataentryconfig.DirectionIncoming}
		q.Params["proj"] = dataentryconfig.QueryParam{Relation: "belongs", Direction: dataentryconfig.DirectionOutgoing}
		for _, t := range []string{"task", "issue"} {
			one := q
			one.EntityType = t
			out[name+"_"+t] = one
		}
		q.EntityTypes = []string{"task", "issue"}
		out[name] = q
	}
	return out
}

// queryRowsApp serves queryRowsQueries over st.
type queryRowsApp struct {
	*App
	acl *acl.Declarative
}

// newQueryRowsApp seeds the projects and the person into the empty st.
func newQueryRowsApp(t *testing.T, st store.Store) queryRowsApp {
	t.Helper()
	app := openQueryRowsApp(t, st)
	seedEntity(app.App, &entity.Entity{ID: "rowreader", Type: "person", Properties: map[string]any{"title": "Row reader"}})
	for _, id := range []string{"PRJ-1", "PRJ-2"} {
		seedEntity(app.App, &entity.Entity{ID: id, Type: "project", Properties: map[string]any{"title": "Project " + id}})
	}
	return app
}

// openQueryRowsApp serves st as it is. The search index holds the rows st has
// at this moment.
func openQueryRowsApp(t *testing.T, st store.Store) queryRowsApp {
	t.Helper()
	cfg := &Config{Queries: queryRowsQueries()}
	app := newAppFromParts(cfg, queryRowsMeta(), newFixture(), appbuildtest.WithStore(st))
	wireRealViewConditions(t, app)
	var policy acl.Policy
	require.NoError(t, yaml.Unmarshal([]byte(queryRowsACL), &policy))
	acltest.CompileRowConditions(t, &policy)
	d := mustNewACL(t, &policy, app.store)
	resolver, err := affordances.New(app.Meta(), storeRelationLookup{st: app.store}, d)
	require.NoError(t, err)
	setTestACL(t, app, d)
	setTestResolver(t, app, &policyResolver{inner: resolver})
	return queryRowsApp{App: app, acl: d}
}

// seedRow stores a row whose type follows from its id and links it to the
// projects. The manual order of the relation is the reverse of the ids, so a
// read that follows it shows.
func (a queryRowsApp) seedRow(id, title, status, note string, projects ...string) {
	typ := "task"
	if strings.HasPrefix(id, "ISS-") {
		typ = "issue"
	}
	seedEntity(a.App, &entity.Entity{ID: id, Type: typ, Properties: map[string]any{
		"title": title, "status": status, "note": note,
	}})
	for _, p := range projects {
		_, err := a.store.CreateRelation(context.Background(), entity.RelationKey{From: id, Type: "belongs", To: p},
			&store.RelationData{Properties: map[string]any{metamodel.OrderPropertyIn: 100 - float64(id[len(id)-1])}})
		if err != nil {
			panic(err)
		}
	}
}

func (a queryRowsApp) seedTasks() {
	a.seedRow("TASK-1", "Delta", "open", "n4", "PRJ-1")
	a.seedRow("TASK-2", "Alpha", "hot", "n1", "PRJ-1")
	a.seedRow("TASK-3", "Echo", "done", "n2", "PRJ-1")
	a.seedRow("TASK-4", "Bravo", "hot", "n3", "PRJ-2")
}

func (a queryRowsApp) seedIssues() {
	a.seedRow("ISS-1", "Charlie", "hot", "n9", "PRJ-1")
	a.seedRow("ISS-2", "Alpha", "open", "n8", "PRJ-1")
	a.seedRow("ISS-3", "Foxtrot", "done", "n7")
	a.seedRow("ISS-4", "Golf", "hot", "n6", "PRJ-2")
	seedRelation(a.App, entity.NewRelation("rowreader", "viewer-of", "ISS-1"))
	seedRelation(a.App, entity.NewRelation("rowreader", "viewer-of", "ISS-3"))
}

func (a queryRowsApp) get(
	ctx context.Context, t *testing.T, user, id, query string,
) (v1.ListResponse, *httptest.ResponseRecorder) {
	t.Helper()
	ctx = gateCtxFor(principal.With(ctx, principal.Principal{User: user, Tool: principal.ToolDataEntry}), t, a.acl)
	req := httptest.NewRequest(http.MethodGet, queryRowsPrefix+id+"/rows?"+query, http.NoBody).WithContext(ctx)
	rec := httptest.NewRecorder()
	a.entities.handleV1QueryRows(rec, req)
	var resp v1.ListResponse
	if rec.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp), rec.Body.String())
	}
	return resp, rec
}

// search reads target, a path of one of the three routes with a search text.
func (a queryRowsApp) search(t *testing.T, user, target string) *httptest.ResponseRecorder {
	t.Helper()
	ctx := gateCtxFor(principal.With(t.Context(), principal.Principal{User: user, Tool: principal.ToolDataEntry}), t, a.acl)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/"+target, http.NoBody).WithContext(ctx)
	rec := httptest.NewRecorder()
	switch path, _, _ := strings.Cut(target, "?"); path {
	case "_search":
		a.entities.handleV1Search(rec, req)
	case "tasks":
		a.entities.handleV1ListEntities(rec, req, "task", "tasks")
	default:
		a.entities.handleV1QueryRows(rec, req)
	}
	return rec
}

func (a queryRowsApp) rows(t *testing.T, user, id, query string) v1.ListResponse {
	t.Helper()
	resp, rec := a.get(t.Context(), t, user, id, query)
	require.Equal(t, http.StatusOK, rec.Code, "%s %s?%s: %s", user, id, query, rec.Body)
	return resp
}

// TestQueryRows_DeniedTypeAddsNothing pins that rows of a type the reader may
// not read change nothing in the answer: not the rows, the total, the order
// or the status.
func TestQueryRows_DeniedTypeAddsNothing(t *testing.T) {
	requests := []struct{ id, query string }{
		{"all", ""},
		{"all", "sort=-title&per_page=2&page=2"},
		{"work", "p.hot=true"},
		{"work", "sort=note"},
		{"recent", "via=0&context=PRJ-1"},
		{"by_note", ""},
		{"all", "include=belongs"},
	}
	for name, open := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			st := open(t)
			app := newQueryRowsApp(t, st)
			app.seedTasks()
			before := make([]string, len(requests))
			for i, r := range requests {
				resp, rec := app.get(t.Context(), t, "taskreader", r.id, r.query)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				require.NotEmpty(t, resp.Data, "%v pins nothing without rows", r)
				before[i] = rec.Body.String()
			}
			app.seedIssues()
			for i, r := range requests {
				_, rec := app.get(t.Context(), t, "taskreader", r.id, r.query)
				require.Equal(t, before[i], rec.Body.String(), "%s?%s", r.id, r.query)
			}
			require.Equal(t, 8, app.rows(t, "admin", "all", "").Meta.Total, "the issues exist")
		})
	}
}

// TestQueryRows_MatchesPerTypeReads pins that a query over several types gives
// each reader the rows that the same query per type gives, in one order and
// with the sum of the totals, on every page.
func TestQueryRows_MatchesPerTypeReads(t *testing.T) {
	requests := []struct{ id, query string }{
		{"all", ""},
		{"all", "sort=-title"},
		{"work", ""},
		{"work", "p.hot=true"},
		{"work", "p.status=open&p.status=hot"},
		{"work", "via=0&context=PRJ-1"},
		{"work", "via=0&context=PRJ-1&p.hot=true"},
		{"all", "q=Alpha"},
		{"all", "q=Alpha&via=0&context=PRJ-1"},
	}
	for name, open := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			st := open(t)
			app := newQueryRowsApp(t, st)
			app.seedTasks()
			app.seedIssues()
			app = openQueryRowsApp(t, st)
			require.Equal(t, 2, app.rows(t, "admin", "all", "q=Alpha").Meta.Total, "the search finds rows")
			for _, user := range []string{"admin", "taskreader", "rowreader", "noteless"} {
				for _, r := range requests {
					t.Run(user+"/"+r.id+"?"+r.query, func(t *testing.T) {
						perType := app.rows(t, user, r.id+"_task", r.query+"&sort="+sortOf(r.query))
						issues := app.rows(t, user, r.id+"_issue", r.query+"&sort="+sortOf(r.query))
						want := slices.Concat(perType.Data, issues.Data)
						total := perType.Meta.Total + issues.Meta.Total
						desc := strings.Contains(r.query, "-title")
						slices.SortFunc(want, func(a, b v1.Entity) int {
							c := cmp.Compare(a.Properties["title"].(string), b.Properties["title"].(string))
							if desc {
								c = -c
							}
							return cmp.Or(c, cmp.Compare(a.ID, b.ID))
						})
						for page := 1; page <= len(want)/2+2; page++ {
							got := app.rows(t, user, r.id, fmt.Sprintf("%s&per_page=2&page=%d", r.query, page))
							require.Equal(t, total, got.Meta.Total, "total")
							start := min((page-1)*2, len(want))
							end := min(start+2, len(want))
							require.Equal(t, end < len(want), got.Meta.HasMore, "has_more on page %d", page)
							require.Len(t, got.Data, end-start)
							for i, row := range want[start:end] {
								require.Equal(t, row, got.Data[i], "page %d row %d", page, i)
							}
						}
					})
				}
			}
		})
	}
}

// sortOf is the sort a request without one gets from the query.
func sortOf(query string) string {
	if strings.Contains(query, "sort=-title") {
		return "-title"
	}
	return "title"
}

// TestQueryRows_FieldHiddenOnOneType pins that a sort or param on a property
// hidden on one of the types is refused, as on the read of that type.
func TestQueryRows_FieldHiddenOnOneType(t *testing.T) {
	for name, open := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			st := open(t)
			app := newQueryRowsApp(t, st)
			app.seedTasks()
			app.seedIssues()
			for _, query := range []string{"sort=note", "sort=-note", "sort=title,note", "p.note=n9", "p.note=n1&p.note=n9"} {
				_, rec := app.get(t.Context(), t, "noteless", "work", query)
				assertUnreadablePropertyRejected(t, rec, "note")
				require.NotEmpty(t, app.rows(t, "admin", "work", query).Data, query)
			}
		})
	}
}

var updatedStamp = regexp.MustCompile(`"_updated":"[^"]*"`)

// TestQueryRows_HiddenDefaultSortFallsBackToID pins that a query whose own
// sort names a hidden property gives the rows in order of their id and says
// so, and that the hidden value changes nothing.
func TestQueryRows_HiddenDefaultSortFallsBackToID(t *testing.T) {
	for name, open := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			st := open(t)
			app := newQueryRowsApp(t, st)
			app.seedTasks()
			app.seedIssues()
			requests := []struct {
				id, query string
				want      []string
			}{
				{"by_note", "", []string{"ISS-1", "ISS-2", "ISS-3", "ISS-4", "TASK-1", "TASK-2", "TASK-3", "TASK-4"}},
				{"by_note", "via=0&context=PRJ-1", []string{"ISS-1", "ISS-2", "TASK-1", "TASK-2", "TASK-3"}},
				{"by_note_issue", "", []string{"ISS-1", "ISS-2", "ISS-3", "ISS-4"}},
				{"by_note_issue", "via=0&context=PRJ-1", []string{"ISS-1", "ISS-2"}},
			}
			bodies := make([]string, len(requests))
			read := func(i int) string {
				r := requests[i]
				resp, rec := app.get(t.Context(), t, "noteless", r.id, r.query)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				require.Equal(t, r.want, rowIDs(resp), "%s?%s", r.id, r.query)
				require.Equal(t, []string{"note"}, resp.Meta.SortIgnored)
				return updatedStamp.ReplaceAllString(rec.Body.String(), "")
			}
			for i := range requests {
				bodies[i] = read(i)
			}
			e, err := st.GetEntity(t.Context(), entity.Ref{ID: "ISS-1"})
			require.NoError(t, err)
			e.Properties["note"] = "a0"
			require.NoError(t, st.UpdateEntity(t.Context(), e))
			for i := range requests {
				require.Equal(t, bodies[i], read(i))
			}

			seen := app.rows(t, "admin", "by_note", "")
			require.Equal(t, "ISS-1", seen.Data[0].ID, "the admin sees the order by note")
			require.Empty(t, seen.Meta.SortIgnored)
			_, rec := app.get(t.Context(), t, "noteless", "by_note", "sort=note")
			assertUnreadablePropertyRejected(t, rec, "note")
		})
	}
}

// TestQueryRows_HiddenContextIsIndistinguishable pins that a context the
// reader may not read, one that does not exist and one of another type give
// the same answer.
func TestQueryRows_HiddenContextIsIndistinguishable(t *testing.T) {
	for name, open := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			st := open(t)
			app := newQueryRowsApp(t, st)
			app.seedTasks()
			app.seedIssues()
			var bodies []string
			for _, context := range []string{"PRJ-1", "PRJ-404", "TASK-1", "rowreader", "PRJ-1@x"} {
				_, rec := app.get(t.Context(), t, "contextless", "all", "via=0&context="+url.QueryEscape(context))
				require.Equal(t, http.StatusNotFound, rec.Code, context)
				bodies = append(bodies, rec.Body.String())
			}
			for _, b := range bodies {
				require.Equal(t, bodies[0], b)
			}
			require.NotEmpty(t, app.rows(t, "admin", "all", "via=0&context=PRJ-1").Data)
		})
	}
}

// TestQueryRows_AnchorCountsReadableRowsOnly pins that the rows and total of a
// read with a context are those related to it that the reader may read. The
// query has no condition, so only the context keeps it off the store path.
func TestQueryRows_AnchorCountsReadableRowsOnly(t *testing.T) {
	for name, open := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			st := open(t)
			app := newQueryRowsApp(t, st)
			app.seedTasks()
			app.seedIssues()
			for user, want := range map[string][]string{
				"admin":      {"ISS-2", "TASK-2", "ISS-1", "TASK-1", "TASK-3"},
				"rowreader":  {"TASK-2", "ISS-1", "TASK-1", "TASK-3"},
				"taskreader": {"TASK-2", "TASK-1", "TASK-3"},
			} {
				got := app.rows(t, user, "all", "via=0&context=PRJ-1")
				require.Equal(t, want, rowIDs(got), user)
				require.Equal(t, len(want), got.Meta.Total, user)
			}
		})
	}
}

// readWithin reads the first page of "recent", whose rows rela judges in Go,
// with limit as the most rows it may read. anchor is the via and context of
// the request.
func (a queryRowsApp) readWithin(
	t *testing.T, user string, limit int, anchor url.Values,
) (ids []string, total int, err error) {
	t.Helper()
	state := a.State()
	ctx := gateCtxFor(principalCtx(user), t, a.acl)
	q := state.Cfg.Queries["recent"]
	reach, err := queryReach(ctx, a.App, state.Meta, q, anchor)
	require.NoError(t, err)
	r := queryRowsRead("recent", q, url.Values{"sort": {"modified,id"}}, reach)
	r.budget = newRowBudget(limit)
	rows, total, err := a.lists.multiTypeListPage(ctx, state, r, 1, 25)
	return entityIDs(rows), total, err
}

// TestQueryRows_ConditionalGrantHidesRows pins that rows a `when:` on the read
// grant hides change nothing: not the answer, and not the number of rows the
// reader may still read.
func TestQueryRows_ConditionalGrantHidesRows(t *testing.T) {
	requests := []struct{ id, query string }{
		{"all", ""}, {"work", ""}, {"recent", ""}, {"work", "p.status=hot&p.status=open"},
		{"all", "via=0&context=PRJ-1"}, {"all", "per_page=1&page=2"},
	}
	for name, open := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			app := newQueryRowsApp(t, open(t))
			app.seedRow("TASK-1", "Delta", "open", "n1", "PRJ-1")
			app.seedRow("TASK-2", "Bravo", "open", "n2", "PRJ-1")
			app.seedRow("ISS-1", "Charlie", "open", "n3", "PRJ-1")
			anchors := []url.Values{{}, {anchorParam: {"0"}, contextParam: {"PRJ-1"}}}
			read := func() (bodies []string) {
				for _, r := range requests {
					resp, rec := app.get(t.Context(), t, "openreader", r.id, r.query)
					require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
					require.Equal(t, 3, resp.Meta.Total, "%s?%s", r.id, r.query)
					bodies = append(bodies, rec.Body.String(), rec.Header().Get("Link"))
				}
				for _, anchor := range anchors {
					_, total, err := app.readWithin(t, "openreader", 3, anchor)
					require.NoError(t, err)
					require.Equal(t, 3, total)
					_, _, err = app.readWithin(t, "openreader", 2, anchor)
					require.ErrorIs(t, err, errReadTooLarge)
				}
				return bodies
			}
			before := read()
			for i := range 4 {
				app.seedRow(fmt.Sprintf("TASK-%d", i+3), "Alpha", "hot", "n0", "PRJ-1")
				app.seedRow(fmt.Sprintf("ISS-%d", i+3), "Alpha", "hot", "n0", "PRJ-1")
			}
			require.Equal(t, before, read())
			require.Equal(t, 11, app.rows(t, "admin", "all", "").Meta.Total, "the hidden rows exist")
		})
	}
}

// TestQueryRows_StoreCalls pins the cost of one page: the number of store
// calls does not depend on the rows on the page or in the store, and the rows
// read follow the page when the store can select them, or the rows related to
// the context. A sort on modified reads every row of the types, up to
// maxQueryJudged.
func TestQueryRows_StoreCalls(t *testing.T) {
	for _, tc := range []struct {
		id, query string
		scans     bool
	}{
		{id: "all"}, {id: "work"}, {id: "all", query: "include=belongs"},
		{id: "all", query: "via=0&context=PRJ-1"}, {id: "recent", scans: true},
	} {
		for _, user := range []string{"admin", "openreader"} {
			t.Run(user+"/"+tc.id+"?"+tc.query, func(t *testing.T) {
				measure := func(rows, pad int) (storetest.Cost, string) {
					counting := storetest.NewCounting(memstore.New())
					app := newQueryRowsApp(t, counting)
					for i := range rows {
						app.seedRow(fmt.Sprintf("TASK-%04d", i), "A", "open", "", "PRJ-1")
						app.seedRow(fmt.Sprintf("ISS-%04d", i), "A", "open", "", "PRJ-1")
					}
					for i := range pad {
						app.seedRow(fmt.Sprintf("TASK-9%04d", i), "Z", "open", "", "PRJ-2")
						app.seedRow(fmt.Sprintf("ISS-9%04d", i), "Z", "open", "", "PRJ-2")
					}
					counting.Reset()
					got := app.rows(t, user, tc.id, tc.query+"&per_page=100")
					require.GreaterOrEqual(t, len(got.Data), 2*rows)
					return counting.Cost(), counting.String()
				}
				small, smallDetail := measure(10, 0)
				large, largeDetail := measure(50, 0)
				require.Equal(t, small.Calls, large.Calls, "%s | %s", smallDetail, largeDetail)
				if tc.scans {
					padded, detail := measure(10, storetest.ScaleLarge)
					require.Equal(t, small.Calls, padded.Calls, "%s | %s", smallDetail, detail)
					return
				}
				storetest.AssertScaleFree(t, func(pad int) (storetest.Cost, string) { return measure(50, pad) })
			})
		}
	}
}

// TestQueryRows_HiddenLinksDoNotCount pins that the limit on the rows judged
// counts only rows the reader may read: a context with more hidden rows than
// the limit answers as one with none.
func TestQueryRows_HiddenLinksDoNotCount(t *testing.T) {
	for name, open := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			st := open(t)
			app := newQueryRowsApp(t, st)
			app.seedRow("TASK-1", "One", "open", "", "PRJ-1")
			app.seedRow("TASK-2", "Two", "open", "", "PRJ-1")
			read := func(user string, limit int) ([]string, int, error) {
				return app.readWithin(t, user, limit, url.Values{anchorParam: {"0"}, contextParam: {"PRJ-1"}})
			}
			check := func() {
				ids, total, err := read("taskreader", 2)
				require.NoError(t, err)
				require.Equal(t, []string{"TASK-1", "TASK-2"}, ids)
				require.Equal(t, 2, total)
				_, _, err = read("taskreader", 1)
				require.ErrorIs(t, err, errReadTooLarge)
			}
			check()
			for i := range 5 {
				app.seedRow(fmt.Sprintf("ISS-%d", i+1), "Hidden", "open", "", "PRJ-1")
			}
			check()
			_, _, err := read("admin", 6)
			require.ErrorIs(t, err, errReadTooLarge, "the limit is shared by the types")
			_, total, err := read("admin", 7)
			require.NoError(t, err)
			require.Equal(t, 7, total)
		})
	}
}

// TestQueryRows_IncludeHidesRows pins that an include leaves out a related row
// the reader may not read.
func TestQueryRows_IncludeHidesRows(t *testing.T) {
	for name, open := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			st := open(t)
			app := newQueryRowsApp(t, st)
			app.seedTasks()
			app.seedIssues()
			_, rec := app.get(t.Context(), t, "contextless", "all", "include=belongs")
			require.Equal(t, http.StatusOK, rec.Code)
			require.NotContains(t, rec.Body.String(), "PRJ-")
			require.NotContains(t, rec.Body.String(), "included")
			_, rec = app.get(t.Context(), t, "admin", "all", "include=belongs")
			require.Contains(t, rec.Body.String(), "Project PRJ-1")
		})
	}
}

// TestQueryRows_UncompiledConditionFails pins that a condition that compiles
// for one type only fails the whole read, also when the other type has no rows
// or is hidden, and that no read uses the condition of a type the query does
// not have.
func TestQueryRows_UncompiledConditionFails(t *testing.T) {
	app := newQueryRowsApp(t, memstore.New())
	app.seedTasks()
	types := []string{"task", "issue"}
	app.State().Cfg.Queries["broken"] = dataentryconfig.Query{EntityTypes: types, Where: "entity.effort == 'x'"}
	app.State().Cfg.Queries["broken_mark"] = dataentryconfig.Query{
		EntityTypes: types, Marks: map[string]string{"m": "entity.effort == 'x'"},
		Params: map[string]dataentryconfig.QueryParam{"m": {Mark: "m"}},
	}
	for _, user := range []string{"admin", "taskreader"} {
		for id, query := range map[string]string{"broken": "", "broken_mark": "p.m=true"} {
			_, rec := app.get(t.Context(), t, user, id, query)
			require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "view_condition_not_compiled")
			require.NotContains(t, rec.Body.String(), "TASK-")
		}
	}
	require.Len(t, app.rows(t, "admin", "broken_mark", "").Data, 4, "a mark that is off does not count")

	for _, tc := range []struct{ typ, id string }{
		{"project", "work:project"}, {"project", "work:task"}, {"task", "work"}, {"task", "nope:task"},
		{"issue", "work_task"}, {"task", "work_task:task"},
	} {
		_, err := requestViewCondition(app.viewConditions, app.State(), tc.typ, url.Values{queryIDParam: {tc.id}})
		require.ErrorIs(t, err, errBadFilter, "%s read as %s", tc.id, tc.typ)
	}
	for _, id := range []string{"work", "work:task"} {
		_, rec := listEntitiesAs(principalCtx("admin"), t, app.App, app.acl, "task", "tasks", "query_id="+id)
		require.Equal(t, http.StatusNotFound, rec.Code, id)
	}
}

// TestQueryRows_UnderAWorld pins that the world holds for every type of the
// query: a type with faces gives the world's face only.
func TestQueryRows_UnderAWorld(t *testing.T) {
	app := facedTicketApp(t)
	wireRealViewConditions(t, app)
	for _, e := range []*entity.Entity{
		{ID: "TKT-1", Type: "ticket", Face: "draft", Properties: map[string]any{"title": "SECRET DRAFT"}},
		{ID: "TKT-1", Type: "ticket", Face: "published", Properties: map[string]any{"title": "Published"}},
		{ID: "TKT-2", Type: "ticket", Face: "draft", Properties: map[string]any{"title": "SECRET DRAFT too"}},
		{ID: "FEAT-1", Type: "feature", Properties: map[string]any{"title": "Feature"}},
	} {
		seedEntity(app, e)
	}
	types := []string{"ticket", "feature"}
	app.State().Cfg.Queries = map[string]dataentryconfig.Query{
		"plain":    {EntityTypes: types},
		"modified": {EntityTypes: types, Sort: []dataentryconfig.SortSpec{{Property: "modified"}}},
		"judged":   {EntityTypes: types, Where: "entity.title ~= 'x'"},
	}
	d := mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"reader": {Read: []string{"*"}}},
		Assignments: map[string]string{"alice": "reader"},
	}, app.store)
	setTestACL(t, app, d)
	ctx := withWorld(t.Context(), worldHandle{name: "published", scope: store.NewWorldScope(
		map[string]store.TypeResolution{
			"ticket": {Chain: []entity.Face{"published"}, Fallback: store.FallbackExclude},
		})})
	for _, id := range []string{"plain", "modified", "judged"} {
		resp, rec := queryRowsApp{App: app, acl: d}.get(ctx, t, "alice", id, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "SECRET")
		got := rowIDs(resp)
		slices.Sort(got)
		require.Equal(t, []string{"FEAT-1", "TKT-1"}, got, id)
		require.Equal(t, 2, resp.Meta.Total)
		require.NotNil(t, resp.Data[0].World)
	}
}

// countingMatcher keeps every row and counts the rows it judged.
type countingMatcher struct{ judged *int }

func (m countingMatcher) MatchPage(
	_ context.Context, rows []*entity.Entity, _ relresolve.Gate, _ relresolve.Match,
) ([]bool, error) {
	*m.judged += len(rows)
	return slices.Repeat([]bool{true}, len(rows)), nil
}

// paddedTasks answers every collection read of tasks with a fixed number of
// made-up rows, because storing that many takes too long.
type paddedTasks struct {
	store.Store
	tasks int
}

func (p *paddedTasks) GraphQueryHeaders(ctx context.Context, q store.GraphQuery) iter.Seq2[store.EntityHeader, error] {
	if q.EntityType != "task" {
		return store.GraphQueryHeaders(ctx, p.Store, q)
	}
	end := p.tasks
	if q.Limit > 0 {
		end = min(end, q.Offset+q.Limit)
	}
	return func(yield func(store.EntityHeader, error) bool) {
		for i := q.Offset; i < end; i++ {
			h := store.EntityHeader{
				ID: fmt.Sprintf("TASK-%05d", i), Type: "task", Properties: map[string]any{"title": "T"},
			}
			if !yield(h, nil) {
				return
			}
		}
	}
}

func (p *paddedTasks) CountMatched(ctx context.Context, q store.GraphQuery) (int, error) {
	if q.EntityType != "task" {
		return store.CountMatched(ctx, p.Store, q)
	}
	return p.tasks, nil
}

// TestQueryRows_Limits pins each limit of the route: what it allows at the
// limit and refuses one above it.
func TestQueryRows_Limits(t *testing.T) {
	padded := &paddedTasks{Store: memstore.New()}
	app := newQueryRowsApp(t, padded)
	status := func(id, query string) (int, string) {
		_, rec := app.get(t.Context(), t, "admin", id, query)
		return rec.Code, rec.Body.String()
	}

	t.Run("include", func(t *testing.T) {
		for _, id := range []string{"all", "all_task"} {
			code, body := status(id, "include=belongs,belongs.belongs.belongs")
			require.Equal(t, http.StatusOK, code, body)
			code, _ = status(id, "include=belongs,belongs.belongs.belongs.belongs")
			require.Equal(t, http.StatusBadRequest, code)
			code, _ = status(id, "include=belongs&include=a.b.c.d")
			require.Equal(t, http.StatusBadRequest, code)
		}
	})

	t.Run("q with as_of", func(t *testing.T) {
		for _, id := range []string{"all", "all_task"} {
			code, _ := status(id, "q=x&as_of=2026-01-01T00:00:00Z")
			require.Equal(t, http.StatusBadRequest, code)
			code, _ = status(id, "as_of=2026-01-01T00:00:00Z")
			require.Equal(t, http.StatusOK, code)
		}
	})

	t.Run("q", func(t *testing.T) {
		for _, id := range []string{"all", "all_task"} {
			code, body := status(id, "q="+strings.Repeat("%C3%A9+", maxQuerySearchLength/2))
			require.Equal(t, http.StatusOK, code, body)
			code, _ = status(id, "q="+strings.Repeat("e", maxQuerySearchLength+1))
			require.Equal(t, http.StatusBadRequest, code)
		}
	})

	t.Run("page window", func(t *testing.T) {
		for query, want := range map[string]int{
			"per_page=100&page=50":                  http.StatusOK,
			"per_page=100&page=51":                  http.StatusBadRequest,
			"per_page=1&page=5000":                  http.StatusOK,
			"per_page=1&page=5001":                  http.StatusBadRequest,
			"per_page=100&page=9223372036854775807": http.StatusBadRequest,
		} {
			code, body := status("all", query)
			require.Equal(t, want, code, "%s: %s", query, body)
		}
		code, _ := status("all_task", "per_page=100&page=101")
		require.Equal(t, http.StatusOK, code, "a query with one type has no window")
		for _, id := range []string{"all_task", "recent_task"} {
			code, body := status(id, "per_page=2&page=9223372036854775807")
			require.Equal(t, http.StatusBadRequest, code, body)
			require.Contains(t, body, "invalid_page")
		}
	})

	judged := 0
	fn := func(*dataentryconfig.Config, *metamodel.Metamodel) (ViewConditionLookup, []string) {
		return func(kind, _ string) (ViewConditionMatcher, bool) {
			return countingMatcher{judged: &judged}, kind == viewKindQuery
		}, nil
	}
	require.NoError(t, app.SetViewConditions(fn))
	padded.tasks = maxQueryJudged - 1
	app.seedRow("ISS-1", "I", "open", "")

	t.Run("rows judged", func(t *testing.T) {
		resp, rec := app.get(t.Context(), t, "admin", "work", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, maxQueryJudged, resp.Meta.Total)
		require.Equal(t, maxQueryJudged, judged)
	})

	t.Run("links stop at the window", func(t *testing.T) {
		resp, rec := app.get(t.Context(), t, "admin", "all", "per_page=100&page=50")
		require.Equal(t, http.StatusOK, rec.Code)
		require.Len(t, resp.Data, 100)
		require.Equal(t, maxQueryJudged, resp.Meta.Total)
		require.False(t, resp.Meta.HasMore)
		require.NotContains(t, rec.Header().Get("Link"), `rel="next"`)
		require.Contains(t, rec.Header().Get("Link"), "/api/v1/_queries/all/rows?page=50&per_page=100>; rel=\"last\"")
		resp, rec = app.get(t.Context(), t, "admin", "all", "per_page=100&page=49")
		require.True(t, resp.Meta.HasMore)
		require.Contains(t, rec.Header().Get("Link"), `rel="next"`)
	})

	app.seedRow("ISS-2", "I", "open", "")
	t.Run("one row too many", func(t *testing.T) {
		judged = 0
		code, body := status("work", "")
		require.Equal(t, http.StatusUnprocessableEntity, code)
		require.Contains(t, body, "read_too_large")
		require.Equal(t, maxQueryJudged-1, judged, "the condition of the type over the limit does not run")
		code, body = status("all", "")
		require.Equal(t, http.StatusOK, code, "the store selects these rows: %s", body)
		code, _ = status("recent_task", "")
		require.Equal(t, http.StatusOK, code, "a query with one type has no limit")
	})
}

// TestQueryRows_RefusesUndeclared pins that the route takes its own parameters
// and the params of the query, and nothing else.
func TestQueryRows_RefusesUndeclared(t *testing.T) {
	app := newQueryRowsApp(t, memstore.New())
	app.seedTasks()
	for _, id := range []string{"work", "work_task"} {
		for _, query := range []string{
			"query_id=all", "query_mark=hot", "list_id=x", "kanban_id=x", "scope_page=x", "scope_tab=x", "anchor=PRJ-1",
			"group_by=status", "per_group=5", "include_content=true", "relation=belongs", "direction=incoming",
			"filter[status]=hot", "filter[status][ne]=hot", "query_scope=x", "manual_order=1", "summary=x", "fields=title",
			"busy=x", "cursor=x", "p.nope=x", "p.=x", "sort=effort", "via=0", "context=PRJ-1", "via=1&context=PRJ-1",
			"via=0&context=PRJ-1&context=PRJ-2", "p.hot=maybe",
			"p.status=hot;x=1", "p.status=%zz", "%zz=1", "p.status=hot&q=%zz",
			"p.status=%00", "p.status=a%00b", "p.status=%ff", "p.status=hot&p.status=%ff", "q=%00", "via=0&context=%00",
		} {
			_, rec := app.get(t.Context(), t, "admin", id, query)
			require.Equal(t, http.StatusBadRequest, rec.Code, "%s?%s: %s", id, query, rec.Body)
		}
	}
	for _, query := range []string{
		"query_id=work_task&p.status=hot;x=1", "query_id=work_task&p.status=%zz", "query_id=work_task;x=1",
		"query_id=work_task&p.status=%00", "query_id=work_task&p.status=%ff",
		"query%5Fid=work_task;x=1", "query_id=work_task&p.status=hot;x=1", "%71uery_id=work_task;x", "status=a;b",
	} {
		_, rec := listEntitiesAs(principalCtx("admin"), t, app.App, app.acl, "task", "tasks", query)
		require.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", query, rec.Body)
	}
	_, rec := app.get(t.Context(), t, "admin", "work", strings.Repeat("x", 5000)+"=1")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Less(t, rec.Body.Len(), 400, "the error shortens the text of the request")
	_, rec = app.get(t.Context(), t, "admin", "nope", "")
	require.Equal(t, http.StatusNotFound, rec.Code)

	post := httptest.NewRecorder()
	app.entities.handleV1QueryRows(post, httptest.NewRequest(http.MethodPost, queryRowsPrefix+"work/rows", http.NoBody))
	require.Equal(t, http.StatusMethodNotAllowed, post.Code)
}

// TestQueryRows_SortOnTitle pins that a read of several types sorts on title
// only when every type declares it alike.
func TestQueryRows_SortOnTitle(t *testing.T) {
	app := newQueryRowsApp(t, memstore.New())
	app.seedTasks()
	require.NotEmpty(t, app.rows(t, "admin", "recent", "sort=title").Data)
	issue := app.State().Meta.Entities["issue"]
	issue.Properties["title"] = metamodel.PropertyDef{Type: "integer"}
	_, rec := app.get(t.Context(), t, "admin", "recent", "sort=title")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.NotEmpty(t, app.rows(t, "admin", "recent_task", "sort=title").Data)
}

// TestAllOf_OffersAStoreForm pins that a where together with a mark stays on
// the store path, and gives the rows the Go path gives.
func TestAllOf_OffersAStoreForm(t *testing.T) {
	app := newQueryRowsApp(t, memstore.New())
	app.seedTasks()
	app.seedIssues()
	query := url.Values{queryIDParam: {"work:task"}, queryMarkParam: {"hot"}}
	m, err := requestViewCondition(app.viewConditions, app.State(), "task", query)
	require.NoError(t, err)
	ctx := gateCtxFor(principalCtx("admin"), t, app.acl)
	frag, empty, ok := lowerViewCondition(ctx, m, app.fieldResolver, "task")
	require.True(t, ok)
	require.False(t, empty)
	n := 0
	for _, herr := range store.GraphQueryHeaders(ctx, app.store, store.GraphQuery{
		EntityType: "task", Faces: store.AllFaces(), Props: frag.Props, Related: frag.Related, Where: frag.Where,
	}) {
		require.NoError(t, herr)
		n++
	}
	require.Equal(t, 2, n)

	judged := 0
	_, lowers := allOf([]ViewConditionMatcher{m, countingMatcher{judged: &judged}}).(viewConditionLowerer)
	require.False(t, lowers, "one part without a store form keeps the Go path")
}

// TestFieldUses_CoversQueries pins that the load-time warnings name each
// property a query reads that some role can hide, and what its readers get.
func TestFieldUses_CoversQueries(t *testing.T) {
	policy := &acl.Policy{Roles: map[string]acl.RoleDef{"viewer": {
		Read: []string{"issue"}, Visible: map[string][]acl.FieldGrant{"issue": {{Field: "title"}}},
	}}}
	types := []string{"task", "issue"}
	status := []dataentryconfig.FilterConfig{{Property: "status", Operator: "=", Value: "x"}}
	cfg := &Config{Queries: map[string]dataentryconfig.Query{
		"filter": {EntityTypes: types, Filters: status},
		"param":  {EntityTypes: types, Params: map[string]dataentryconfig.QueryParam{"s": {Property: "status"}}},
		"facet":  {EntityType: "issue", Facets: []string{"status"}},
		"sort":   {EntityTypes: types, Sort: []dataentryconfig.SortSpec{{Property: "status"}, {Property: "modified"}}},
		"where":  {EntityTypes: types, Where: "entity.status == 'x'"},
		"mark":   {EntityType: "issue", Marks: map[string]string{"m": "entity.note == 'x'"}},
		"title":  {EntityTypes: types, Sort: []dataentryconfig.SortSpec{{Property: "title"}}, Where: "entity.title == 'x'"},
	}}
	meta := queryRowsMeta()
	refused := "gets 400 property_not_visible there"
	require.Equal(t, []string{
		"query \"facet\" sorts, groups or filters on \"status\", which role(s) viewer can hide with `visible:`; " +
			"a reader who sees it only through those roles " + refused,
		"query \"filter\" sorts, groups or filters on \"status\", which role(s) viewer can hide with `visible:`; " +
			"a reader who sees it only through those roles " + refused,
		"query \"param\" sorts, groups or filters on \"status\", which role(s) viewer can hide with `visible:`; " +
			"a reader who sees it only through those roles " + refused,
		"query \"sort\" sorts by default on \"status\", which role(s) viewer can hide with `visible:`; " +
			"a reader who sees it only through those roles gets the rows in order of their id",
	}, listVisibilityConflicts(cfg, meta, policy))

	fn := AdaptViewConditions(appbuild.ViewConditions)
	uses := queryConditionUses(fn, &Schema{Cfg: cfg, Meta: meta})
	require.Equal(t, []string{
		"query \"mark\" selects rows by \"note\", which role(s) viewer can hide with `visible:`; " +
			"a reader who sees it only through those roles gets the rows that match without its value",
		"query \"where\" selects rows by \"status\", which role(s) viewer can hide with `visible:`; " +
			"a reader who sees it only through those roles gets the rows that match without its value",
	}, fieldUseConflicts(uses, meta, policy))
}

// TestSearch_RefusalDoesNotDependOnHiddenRows pins that a search is refused,
// or answers with the same rows, whether or not rows the reader may not see
// hold words that match, also just under and over each limit on the text.
// It compares the rows of /_search in the order of their id.
func TestSearch_RefusalDoesNotDependOnHiddenRows(t *testing.T) {
	words := make([]string, search.MaxTerms+1)
	for i := range words {
		words[i] = fmt.Sprintf("hidden%dx", i)
	}
	texts := map[string]int{
		"hid*": 200, "*idd*": 200, "?idden1x": 200, "alpha* hid* *idd* hidden? a*": 200,
		"alpha* hid* *idd* hidden? a* b*": 400, "*id*": 400, "????": 400, "???": 200, "*": 200,
		"a" + strings.Repeat("?", 99): 200, "a" + strings.Repeat("?", 100): 400,
		"*idd????": 200, "*idd?????": 400, "hidden1x": 200, "alpha hidden1x hid* ?": 200,
		strings.Join(words[1:], " "): 200, strings.Join(words, " "): 400,
		strings.Repeat("a", 1000): 200, strings.Repeat("a", 1001): 400,
	}
	for name, open := range queryRowsStores {
		t.Run(name, func(t *testing.T) {
			st := open(t)
			app := newQueryRowsApp(t, st)
			app.seedRow("TASK-1", "Alpha beta", "open", "n1", "PRJ-1")
			app.seedRow("TASK-2", "Alpha", "open", "n2 bravo", "PRJ-1")
			app.seedRow("ISS-1", "Bravo alpha", "open", "n3", "PRJ-1")
			read := func() map[string]string {
				reader := openQueryRowsApp(t, st)
				bodies := map[string]string{}
				for text, status := range texts {
					for _, target := range []string{"_queries/all/rows?q=", "tasks?q=", "_search?q=sort:id+"} {
						rec := reader.search(t, "openreader", target+url.QueryEscape(text))
						require.Equal(t, status, rec.Code, "%s%s: %s", target, text, rec.Body)
						bodies[target+text] = rec.Body.String()
					}
				}
				return bodies
			}
			before := read()
			for i, w := range words {
				var note strings.Builder
				for j := range 40 {
					fmt.Fprintf(&note, "%s%d ", w, j)
				}
				app.seedRow(fmt.Sprintf("TASK-%d", i+3), w+" alpha", "hot", note.String(), "PRJ-1")
				app.seedRow(fmt.Sprintf("ISS-%d", i+3), w, "hot", w+" beta", "PRJ-1")
			}
			require.Equal(t, before, read())
		})
	}
}
