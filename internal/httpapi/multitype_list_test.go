package httpapi

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// multiTypeRows is one seeded row of the two-type fixture.
type multiTypeRow struct{ id, typ, title string }

var multiTypeFixture = []multiTypeRow{
	{"TKT-001", "ticket", "Delta"},
	{"TKT-002", "ticket", "Alpha"},
	{"TKT-003", "ticket", "Echo"},
	{"TKT-004", "ticket", "Bravo"},
	{"FEAT-001", "feature", "Charlie"},
	{"FEAT-002", "feature", "Alpha"},
	{"FEAT-003", "feature", "Foxtrot"},
}

func newMultiTypeListApp(t *testing.T, list dataentryconfig.List, policy *acl.Policy) (*App, *acl.Declarative) {
	t.Helper()
	app := newTestAppV1(t)
	for _, r := range multiTypeFixture {
		seedEntity(app, &entity.Entity{ID: r.id, Type: r.typ, Properties: map[string]any{"title": r.title}})
	}
	if list.EntityTypes == nil && list.EntityType == "" {
		list.EntityTypes = []string{"ticket", "feature"}
	}
	if list.Columns == nil {
		list.Columns = []dataentryconfig.ListColumn{{Property: "title"}}
	}
	app.State().Cfg.Lists["inbox"] = list
	if policy == nil {
		policy = &acl.Policy{
			Roles:       map[string]acl.RoleDef{"reader": {Read: []string{"ticket", "feature"}}},
			Assignments: map[string]string{"alice": "reader"},
		}
	}
	d := mustNewACL(t, policy, app.store)
	setTestACL(t, app, d)
	return app, d
}

func listRowsAs(
	ctx context.Context, t *testing.T, app *App, d *acl.Declarative, listID, rawQuery string,
) (v1.ListResponse, *httptest.ResponseRecorder) {
	t.Helper()
	target := listRowsPrefix + listID + "/rows"
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	req := httptest.NewRequest(http.MethodGet, target, http.NoBody)
	if d != nil {
		ctx = gateCtxFor(ctx, t, d)
	}
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()
	app.entities.handleV1ListRows(rec, req)
	var resp v1.ListResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v\n%s", err, rec.Body)
		}
	}
	return resp, rec
}

func rowIDs(resp v1.ListResponse) []string {
	ids := make([]string, 0, len(resp.Data))
	for _, row := range resp.Data {
		ids = append(ids, row.ID)
	}
	return ids
}

// TestMultiTypeList_MatchesReference pins that every page of the merged read
// is the page of one reference order over all rows: title, then id, or id
// alone without a sort. Ties on the title cross types.
func TestMultiTypeList_MatchesReference(t *testing.T) {
	app, d := newMultiTypeListApp(t, dataentryconfig.List{}, nil)
	byTitle := func(desc bool) []string {
		rows := slices.Clone(multiTypeFixture)
		slices.SortFunc(rows, func(a, b multiTypeRow) int {
			c := cmp.Compare(a.title, b.title)
			if desc {
				c = -c
			}
			return cmp.Or(c, cmp.Compare(a.id, b.id))
		})
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.id
		}
		return ids
	}
	byID := byTitle(false)
	slices.Sort(byID)
	cases := []struct {
		sort string
		want []string
	}{
		{"title", byTitle(false)},
		{"-title", byTitle(true)},
		{"", byID},
	}
	for _, tc := range cases {
		for _, perPage := range []int{1, 2, 3, 7, 25} {
			for page := 1; page <= len(multiTypeFixture)/perPage+2; page++ {
				t.Run(fmt.Sprintf("sort=%q/per_page=%d/page=%d", tc.sort, perPage, page), func(t *testing.T) {
					q := fmt.Sprintf("page=%d&per_page=%d", page, perPage)
					if tc.sort != "" {
						q += "&sort=" + tc.sort
					}
					resp, rec := listRowsAs(aliceCtx(), t, app, d, "inbox", q)
					if rec.Code != http.StatusOK {
						t.Fatalf("status %d: %s", rec.Code, rec.Body)
					}
					start := min((page-1)*perPage, len(tc.want))
					want := tc.want[start:min(start+perPage, len(tc.want))]
					if got := rowIDs(resp); !slices.Equal(got, want) {
						t.Errorf("rows = %v, want %v", got, want)
					}
					if resp.Meta.Total != len(multiTypeFixture) {
						t.Errorf("total = %d, want %d", resp.Meta.Total, len(multiTypeFixture))
					}
				})
			}
		}
	}
}

func TestMultiTypeList_ServesEachRowWithItsType(t *testing.T) {
	app, d := newMultiTypeListApp(t, dataentryconfig.List{}, nil)
	resp, rec := listRowsAs(aliceCtx(), t, app, d, "inbox", "sort=title&per_page=2")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	got := []string{resp.Data[0].Type, resp.Data[1].Type}
	if !slices.Equal(got, []string{"feature", "ticket"}) {
		t.Errorf("types = %v, want [feature ticket]", got)
	}
	if link := rec.Header().Get("Link"); !strings.Contains(link, "/api/v1/_lists/inbox/rows?page=2") {
		t.Errorf("Link = %q, want the list path", link)
	}
}

// TestMultiTypeList_TypeWithoutReadGrant pins that a type the principal may
// not read adds no rows and nothing to the total.
func TestMultiTypeList_TypeWithoutReadGrant(t *testing.T) {
	app, d := newMultiTypeListApp(t, dataentryconfig.List{}, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"reader": {Read: []string{"ticket"}}},
		Assignments: map[string]string{"alice": "reader"},
	})
	resp, rec := listRowsAs(aliceCtx(), t, app, d, "inbox", "sort=title")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if got := rowIDs(resp); !slices.Equal(got, []string{"TKT-002", "TKT-004", "TKT-001", "TKT-003"}) {
		t.Errorf("rows = %v, want only tickets", got)
	}
	if resp.Meta.Total != 4 {
		t.Errorf("total = %d, want 4", resp.Meta.Total)
	}
}

// TestMultiTypeList_SortOnFieldHiddenOnOneType pins that a sort is refused
// when one member type hides the property, as on a single-type list.
func TestMultiTypeList_SortOnFieldHiddenOnOneType(t *testing.T) {
	app, d := newMultiTypeListApp(t, dataentryconfig.List{}, nil)
	setTestResolver(t, app, typeFieldResolver{hidden: map[string]string{"feature": "title"}})
	_, rec := listRowsAs(aliceCtx(), t, app, d, "inbox", "sort=title")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "property_not_visible") {
		t.Fatalf("status %d: %s, want a property_not_visible 400", rec.Code, rec.Body)
	}
}

// TestMultiTypeList_ConditionPerType pins that the list's condition applies
// to every member type, compiled for each.
func TestMultiTypeList_ConditionPerType(t *testing.T) {
	app, d := newMultiTypeListApp(t, dataentryconfig.List{Condition: "entity.title ~= 'Alpha'"}, nil)
	wireRealViewConditions(t, app)
	resp, rec := listRowsAs(aliceCtx(), t, app, d, "inbox", "sort=title")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if got := rowIDs(resp); !slices.Equal(got, []string{"TKT-004", "FEAT-001", "TKT-001", "TKT-003", "FEAT-003"}) {
		t.Errorf("rows = %v", got)
	}
	if resp.Meta.Total != 5 {
		t.Errorf("total = %d, want 5", resp.Meta.Total)
	}
}

func TestMultiTypeList_RefusedRequests(t *testing.T) {
	app, d := newMultiTypeListApp(t, dataentryconfig.List{}, nil)
	cases := []struct {
		name, query string
		status      int
	}{
		{"include", "include=implements", http.StatusBadRequest},
		{"group_by", "group_by=status", http.StatusBadRequest},
		{"list_id", "list_id=other", http.StatusBadRequest},
		{"filter on a property one type lacks", "filter[status]=open", http.StatusBadRequest},
		{"sort on a property one type lacks", "sort=status", http.StatusBadRequest},
		{"page past the window", "page=1000&per_page=100", http.StatusBadRequest},
		{"page that overflows the window", "page=9223372036854775807&per_page=100", http.StatusBadRequest},
		{"filter on a shared property", "filter[title]=Alpha", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, rec := listRowsAs(aliceCtx(), t, app, d, "inbox", tc.query)
			if rec.Code != tc.status {
				t.Errorf("status %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
		})
	}
}

func TestMultiTypeList_UnknownListAndMethod(t *testing.T) {
	app, d := newMultiTypeListApp(t, dataentryconfig.List{}, nil)
	if _, rec := listRowsAs(aliceCtx(), t, app, d, "nope", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown list: %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, listRowsPrefix+"inbox/rows", http.NoBody)
	rec := httptest.NewRecorder()
	app.entities.handleV1ListRows(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", rec.Code)
	}
}

// TestMultiTypeList_WithoutIdentityFailsClosed pins that a request the ACL
// middleware marked as enforced, but bound no read gate to, gets no rows.
func TestMultiTypeList_WithoutIdentityFailsClosed(t *testing.T) {
	app, _ := newMultiTypeListApp(t, dataentryconfig.List{}, nil)
	resp, rec := listRowsAs(withACLEnforced(aliceCtx()), t, app, nil, "inbox", "sort=title")
	if rec.Code == http.StatusOK && (len(resp.Data) > 0 || resp.Meta.Total > 0) {
		t.Fatalf("served %d rows, total %d, without a bound request", len(resp.Data), resp.Meta.Total)
	}
}

// TestMultiTypeList_TypeKeyedReadRefusesTheList pins that the type-keyed
// read does not serve a list with several types under one of them.
func TestMultiTypeList_TypeKeyedReadRefusesTheList(t *testing.T) {
	app, d := newMultiTypeListApp(t, dataentryconfig.List{}, nil)
	_, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", "list_id=inbox")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "/api/v1/_lists/inbox/rows") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
}

func TestMultiTypeList_SingleTypeListDelegates(t *testing.T) {
	app, d := newMultiTypeListApp(t, dataentryconfig.List{EntityType: "ticket"}, nil)
	resp, rec := listRowsAs(aliceCtx(), t, app, d, "inbox", "sort=title")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if got := rowIDs(resp); !slices.Equal(got, []string{"TKT-002", "TKT-004", "TKT-001", "TKT-003"}) {
		t.Errorf("rows = %v", got)
	}
}

func TestMultiTypeList_CreateActionsPerType(t *testing.T) {
	list := dataentryconfig.List{ListTypes: dataentryconfig.ListTypes{
		EntityTypes: []string{"ticket", "feature"},
		CreateForms: map[string]string{"ticket": "new_ticket", "feature": "new_feature"},
	}}
	app, d := newMultiTypeListApp(t, list, &acl.Policy{
		Roles: map[string]acl.RoleDef{"reader": {
			Read: []string{"ticket", "feature"}, Create: []string{"ticket"},
		}},
		Assignments: map[string]string{"alice": "reader"},
	})
	resp, rec := listRowsAs(aliceCtx(), t, app, d, "inbox", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if !resp.Actions["create:ticket"] || resp.Actions["create:feature"] {
		t.Errorf("_actions = %v, want create:ticket only", resp.Actions)
	}
}

// typeFieldResolver hides one property per type from every row.
type typeFieldResolver struct {
	fakeResolver
	hidden map[string]string
}

func (r typeFieldResolver) FieldVisibleOnEveryRow(_ context.Context, entityType, property string) bool {
	return r.hidden[entityType] != property
}

// TestMultiTypeList_ConditionIDForAnotherType pins that a per-type
// condition id names one type only on the type-keyed read.
func TestMultiTypeList_ConditionIDForAnotherType(t *testing.T) {
	app, d := newMultiTypeListApp(t, dataentryconfig.List{}, nil)
	query := "list_id=" + dataentryconfig.ListConditionID("inbox", "ticket")
	if _, rec := listEntitiesAs(aliceCtx(), t, app, d, "feature", "features", query); rec.Code != http.StatusBadRequest {
		t.Errorf("features with the ticket condition id: %d %s", rec.Code, rec.Body)
	}
	if _, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", query); rec.Code != http.StatusOK {
		t.Errorf("tickets with the ticket condition id: %d %s", rec.Code, rec.Body)
	}
}

// TestQueryBudget_MultiTypeListPageIsSizeIndependent pins the merged read's
// cost, sorted and unsorted: a fixed number of store calls per member type
// at 10 and 50 rows, and the same rows read over a small and a large store.
// The filter keeps F-PAD off the page: every padding ticket links to it, so
// its edges grow with the store.
func TestQueryBudget_MultiTypeListPageIsSizeIndependent(t *testing.T) {
	for _, sort := range []string{"&sort=title", ""} {
		t.Run("sort="+sort, func(t *testing.T) {
			multiTypeListBudget(t, "per_page=100&filter%5Btitle%5D%5Bne%5D=Zpad+target"+sort)
		})
	}
}

func multiTypeListBudget(t *testing.T, query string) {
	t.Helper()
	b, detail := readsFor(t, func(t *testing.T, app *App, d *acl.Declarative, ctx context.Context) {
		t.Helper()
		app.State().Cfg.Lists["inbox"] = dataentryconfig.List{
			ListTypes: dataentryconfig.ListTypes{EntityTypes: []string{"ticket", "feature"}},
			Columns:   []dataentryconfig.ListColumn{{Property: "title"}},
		}
		resp, rec := listRowsAs(ctx, t, app, d, "inbox", query)
		if rec.Code != http.StatusOK {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		if len(resp.Data) < 10 {
			t.Fatalf("list returned %d rows", len(resp.Data))
		}
	})
	assertBudget(t, "multi-type list page", b, multiTypeListPageBudget, detail)
}

// multiTypeListPageBudget is the store calls of a two-type list page: a
// count and a page read per type, then the page's edges and neighbors once.
const multiTypeListPageBudget = 8

// TestMultiTypeList_UnderAWorld pins that each member type resolves through
// the world: the faced type serves only the world's face, a faceless type
// serves its rows, and the total counts what the world serves.
func TestMultiTypeList_UnderAWorld(t *testing.T) {
	app := facedTicketApp(t)
	ctx := t.Context()
	for _, e := range []*entity.Entity{
		{ID: "TKT-1", Type: "ticket", Face: "draft", Properties: map[string]any{"title": "SECRET DRAFT"}},
		{ID: "TKT-1", Type: "ticket", Face: "published", Properties: map[string]any{"title": "Published"}},
		{ID: "TKT-2", Type: "ticket", Face: "draft", Properties: map[string]any{"title": "Draft only"}},
		{ID: "FEAT-001", Type: "feature", Properties: map[string]any{"title": "Feature"}},
	} {
		if err := app.store.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	app.State().Cfg.Lists["inbox"] = dataentryconfig.List{
		ListTypes: dataentryconfig.ListTypes{EntityTypes: []string{"ticket", "feature"}},
		Columns:   []dataentryconfig.ListColumn{{Property: "title"}},
	}
	d := mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"reader": {Read: []string{"*"}}},
		Assignments: map[string]string{"alice": "reader"},
	}, app.store)
	setTestACL(t, app, d)
	world := withWorld(aliceCtx(), worldHandle{name: "published", scope: store.NewWorldScope(
		map[string]store.TypeResolution{
			"ticket": {Chain: []entity.Face{"published"}, Fallback: store.FallbackExclude},
		})})
	resp, rec := listRowsAs(world, t, app, d, "inbox", "sort=title")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "SECRET DRAFT") || strings.Contains(rec.Body.String(), "Draft only") {
		t.Fatalf("served a draft under the published world: %s", rec.Body)
	}
	if got := rowIDs(resp); !slices.Equal(got, []string{"FEAT-001", "TKT-1"}) || resp.Meta.Total != 2 {
		t.Errorf("rows = %v total %d, want [FEAT-001 TKT-1] total 2", got, resp.Meta.Total)
	}
}

// TestMultiTypeList_DeepestPageCost pins the read at the largest window the
// route allows, page 100 of 100: the same store calls as page 1, a 200 with
// no rows past the end, and the response size of an empty page.
func TestMultiTypeList_DeepestPageCost(t *testing.T) {
	app, counting, d, ctx := newBudgetAppPadded(t, 50, 0, memstore.New(), budgetMeta())
	app.State().Cfg.Lists["inbox"] = dataentryconfig.List{
		ListTypes: dataentryconfig.ListTypes{EntityTypes: []string{"ticket", "feature"}},
		Columns:   []dataentryconfig.ListColumn{{Property: "title"}},
	}
	read := func(query string) (v1.ListResponse, int, map[string]int) {
		counting.Reset()
		resp, rec := listRowsAs(ctx, t, app, d, "inbox", query)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", query, rec.Code, rec.Body)
		}
		return resp, rec.Body.Len(), counting.Calls()
	}
	first, _, firstCalls := read("page=1&per_page=100&sort=title")
	deep, size, deepCalls := read("page=100&per_page=100&sort=title")
	if len(first.Data) == 0 {
		t.Fatal("page 1 is empty, so this pins nothing")
	}
	if len(deep.Data) != 0 || deep.Meta.Total != first.Meta.Total {
		t.Errorf("deepest page: %d rows, total %d; want 0 rows, total %d",
			len(deep.Data), deep.Meta.Total, first.Meta.Total)
	}
	if size > 1024 {
		t.Errorf("deepest page body is %d bytes, want an empty page", size)
	}
	for _, m := range []string{"CountMatched", "GraphQueryHeaders"} {
		if deepCalls[m] != firstCalls[m] {
			t.Errorf("%s: %d calls at page 100, %d at page 1", m, deepCalls[m], firstCalls[m])
		}
	}
}

// TestMultiTypeList_NarrowedByIDs pins that an id set only removes rows from
// the merged read: rows, pages and totals describe the ids the reader may
// read, of the read's own types. FEAT-002 is related but hidden by the ACL.
func TestMultiTypeList_NarrowedByIDs(t *testing.T) {
	list := dataentryconfig.List{ListTypes: dataentryconfig.ListTypes{EntityTypes: []string{"ticket", "feature"}}}
	byRow := &acl.Policy{
		Roles:         map[string]acl.RoleDef{"reader": {Read: []string{"ticket"}}, "viewer": {Read: []string{"feature"}}},
		Assignments:   map[string]string{"alice": "reader"},
		RoleRelations: map[string]acl.RoleRelationDef{"viewer-of": {Confers: "viewer"}},
	}
	app, d := newMultiTypeListApp(t, list, byRow)
	seedEntity(app, &entity.Entity{ID: "alice", Type: "person", Properties: map[string]any{"title": "Alice"}})
	seedRelation(app, entity.NewRelation("alice", "viewer-of", "FEAT-001"))
	seedRelation(app, entity.NewRelation("alice", "viewer-of", "FEAT-003"))

	ids := func(ids ...string) map[string]bool {
		set := make(map[string]bool, len(ids))
		for _, id := range ids {
			set[id] = true
		}
		return set
	}
	related := ids("TKT-001", "TKT-002", "FEAT-001", "FEAT-002", "alice", "TKT-999")
	cases := []struct {
		name          string
		reach         map[string]bool
		query         url.Values
		page, perPage int
		want          []string
		total         int
	}{
		{"not narrowed", nil, url.Values{}, 1, 25,
			[]string{"FEAT-001", "FEAT-003", "TKT-001", "TKT-002", "TKT-003", "TKT-004"}, 6},
		{"narrowed", related, url.Values{}, 1, 25, []string{"FEAT-001", "TKT-001", "TKT-002"}, 3},
		{"sorted second page", related, url.Values{"sort": {"-title"}}, 2, 2, []string{"TKT-002"}, 3},
		{"with a filter", related, url.Values{"filter[title]": {"Alpha"}}, 1, 25, []string{"TKT-002"}, 1},
		{"only hidden ids", ids("FEAT-002"), url.Values{}, 1, 25, []string{}, 0},
		{"no ids", ids(), url.Values{}, 1, 25, []string{}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			read := listRowsRead("inbox", list, tc.query)
			read.reach = tc.reach
			rows, total, err := app.lists.multiTypeListPage(
				gateCtxFor(aliceCtx(), t, d), app.State(), read, tc.page, tc.perPage)
			if err != nil {
				t.Fatal(err)
			}
			if got := entityIDs(rows); !slices.Equal(got, tc.want) || total != tc.total {
				t.Errorf("rows = %v total %d, want %v total %d", got, total, tc.want, tc.total)
			}
		})
	}
}

// FieldValueVisibleOnEveryRow matches FieldVisibleOnEveryRow.
func (r typeFieldResolver) FieldValueVisibleOnEveryRow(ctx context.Context, entityType, property string) bool {
	return r.FieldVisibleOnEveryRow(ctx, entityType, property)
}
