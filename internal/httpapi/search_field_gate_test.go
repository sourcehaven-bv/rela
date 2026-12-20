package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// hiddenFieldSearches is every way a /_search query reads a property: the
// status shortcut, prop: with each operator family, sort: in both
// directions, with and without a type: prefix, and next to free text, which
// sends the query down the Go path rather than the store plan.
var hiddenFieldSearches = []struct{ name, q string }{
	{"status shortcut", "type:ticket status:bravo-secret"},
	{"status shortcut without type", "status:bravo-secret"},
	{"prop eq", "type:ticket prop:status=bravo-secret"},
	{"prop ne", "type:ticket prop:status!=bravo-secret"},
	{"prop glob", "type:ticket prop:status=brav*"},
	{"prop gt", "type:ticket prop:status>b"},
	{"prop lt", "prop:status<b"},
	{"sort asc", "type:ticket sort:status"},
	{"sort desc", "type:ticket sort:status:desc"},
	{"sort without type", "sort:status:desc"},
	{"free text and filter", "Alpha status:bravo-secret"},
	{"free text and sort", "Alpha sort:status"},
}

// TestSearchFieldGate_HiddenPropertyRejected pins MEAS-SEARCH-FILTER-GATED
// (BUG-BINAR2): a /_search filter or sort on a property the principal does
// not see on every row is refused with a 400 naming it, as on the list
// path. The viewer cannot see status; the auditor sees it on some rows.
func TestSearchFieldGate_HiddenPropertyRejected(t *testing.T) {
	app, d := buildFieldPolicyApp(t, listGateACL)
	seedListGateTickets(app)

	for _, who := range []string{"alice", "audrey"} {
		for _, tc := range hiddenFieldSearches {
			t.Run(who+"/"+tc.name, func(t *testing.T) {
				_, rec := searchAs(principalCtx(who), t, app, d, url.QueryEscape(tc.q))
				assertUnreadablePropertyRejected(t, rec, "status")
			})
		}
	}
}

// TestSearchFieldGate_PositionRejected pins the same gate on
// `_position?scope=search`, whose total and neighbors would otherwise come
// from a search filtered and sorted on the hidden value. It covers the
// store plan, the Go path, and a scope narrowed by type.
func TestSearchFieldGate_PositionRejected(t *testing.T) {
	app, d := buildFieldPolicyApp(t, listGateACL)
	seedListGateTickets(app)

	for _, who := range []string{"alice", "audrey"} {
		for _, tc := range hiddenFieldSearches {
			for _, typ := range []string{"", "ticket"} {
				t.Run(who+"/"+tc.name+"/type="+typ, func(t *testing.T) {
					rec := searchPositionAs(t, app, d, who, tc.q, typ)
					assertUnreadablePropertyRejected(t, rec, "status")
				})
			}
		}
	}
}

// TestSearchFieldGate_NoRows: the refusal comes from the policy and the
// query alone, so an empty project answers the same 400.
func TestSearchFieldGate_NoRows(t *testing.T) {
	app, d := buildFieldPolicyApp(t, listGateACL)
	for _, tc := range hiddenFieldSearches {
		t.Run(tc.name, func(t *testing.T) {
			_, rec := searchAs(aliceCtx(), t, app, d, url.QueryEscape(tc.q))
			assertUnreadablePropertyRejected(t, rec, "status")
			assertUnreadablePropertyRejected(t, searchPositionAs(t, app, d, "alice", tc.q, ""), "status")
		})
	}
}

// TestSearchFieldGate_VisiblePropertyServed is the control: the same
// queries are answered for a role that sees status on every row, and a
// viewer may still filter and sort on the field it sees.
func TestSearchFieldGate_VisiblePropertyServed(t *testing.T) {
	app, d := buildFieldPolicyApp(t, listGateACL)
	seedListGateTickets(app)

	for _, tc := range hiddenFieldSearches {
		t.Run("harry/"+tc.name, func(t *testing.T) {
			_, rec := searchAs(principalCtx("harry"), t, app, d, url.QueryEscape(tc.q))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body)
			}
		})
	}
	for _, q := range []string{"type:ticket prop:title=Alpha", "type:ticket sort:title:desc", "Alpha"} {
		t.Run("alice/"+q, func(t *testing.T) {
			_, rec := searchAs(principalCtx("alice"), t, app, d, url.QueryEscape(q))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body)
			}
		})
	}
	rec := searchPositionAs(t, app, d, "harry", "type:ticket sort:status", "ticket")
	if rec.Code != http.StatusOK {
		t.Fatalf("position for harry: %d %s", rec.Code, rec.Body)
	}
}

// searchPositionAs asks /_position where TKT-001 sits in a search scope.
func searchPositionAs(
	t *testing.T, app *App, d *acl.Declarative, who, q, typ string,
) *httptest.ResponseRecorder {
	t.Helper()
	scope := map[string]string{"source": "search", "q": q}
	if typ != "" {
		scope["type"] = typ
	}
	raw, err := json.Marshal(scope)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/_position?id=TKT-001&scope="+url.QueryEscape(string(raw)), http.NoBody)
	req = req.WithContext(gateCtxFor(principalCtx(who), t, d))
	rec := httptest.NewRecorder()
	app.entities.handleV1EntityPosition(rec, req)
	return rec
}

// testSearch is query as a gated search query, for tests that drive the
// query service below the request edge.
func testSearch(query string) gatedSearchQuery { return gatedSearchQuery{text: query} }

// TestGatedSearchQuery_BuiltOnlyByTheGate keeps every gatedSearchQuery
// literal in searchfieldgate.go, so a caller edge can only get one from
// gateSearchQuery.
func TestGatedSearchQuery_BuiltOnlyByTheGate(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "searchfieldgate.go" {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.CompositeLit); ok {
				if id, ok := lit.Type.(*ast.Ident); ok && id.Name == "gatedSearchQuery" {
					t.Errorf("%s: gatedSearchQuery literal outside searchfieldgate.go; build it with gateSearchQuery",
						fset.Position(lit.Pos()))
				}
			}
			return true
		})
	}
}

// gateFields hides the (type, property) pairs in live, and in past as well
// for an as-of read, where the historical rule hides more.
type gateFields struct{ live, past map[[2]string]bool }

func (g gateFields) FieldVisibleOnEveryRow(_ context.Context, typ, property string) bool {
	return !g.live[[2]string{typ, property}]
}

func (g gateFields) FieldValueVisibleOnEveryRow(ctx context.Context, typ, property string) bool {
	return g.FieldVisibleOnEveryRow(ctx, typ, property) && !g.past[[2]string{typ, property}]
}

// TestGateSearchQuery pins which types and rule the gate judges: an alias
// resolves to its type, a type list is checked as a whole, a query without
// type: is checked on every type, virtual sort keys pass, and an as-of read
// uses the historical rule.
func TestGateSearchQuery(t *testing.T) {
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{
		"ticket":  {Aliases: []string{"tkt"}},
		"feature": {},
	}}
	meta.InitAliases()
	fields := gateFields{
		live: map[[2]string]bool{{"ticket", "status"}: true},
		past: map[[2]string]bool{{"feature", "owner"}: true},
	}
	for _, tc := range []struct {
		name, q string
		asOf    bool
		refused string
	}{
		{name: "alias", q: "type:tkt status:open", refused: "status"},
		{name: "type list hides on second", q: "type:feature,ticket sort:status", refused: "status"},
		{name: "no type reaches every type", q: "prop:status=x", refused: "status"},
		{name: "other type passes", q: "type:feature status:open"},
		{name: "visible property", q: "type:ticket prop:title=x sort:title"},
		{name: "virtual sort key", q: "type:ticket sort:modified:desc sort:id"},
		{name: "free text only", q: "status open"},
		{name: "live read ignores the past rule", q: "type:feature prop:owner=amy"},
		{name: "as-of read uses the past rule", q: "type:feature prop:owner=amy", asOf: true, refused: "owner"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.asOf {
				ctx = affordances.WithHistoricalSubject(ctx)
			}
			got, err := gateSearchQuery(ctx, fields, meta, tc.q)
			if tc.refused == "" {
				if err != nil || got.text != tc.q {
					t.Fatalf("gate(%q) = %q, %v; want the query back", tc.q, got.text, err)
				}
				return
			}
			var pnv *propertyNotVisibleError
			if !errors.As(err, &pnv) || pnv.property != tc.refused {
				t.Fatalf("gate(%q) = %v; want a refusal on %q", tc.q, err, tc.refused)
			}
		})
	}
}

// TestGateSearchQuery_CapsSortKeys: a search may name at most maxSortKeys
// sort keys, as a list may.
func TestGateSearchQuery_CapsSortKeys(t *testing.T) {
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{"ticket": {}}}
	q := "type:ticket" + strings.Repeat(" sort:title", maxSortKeys+1)
	if _, err := gateSearchQuery(context.Background(), gateFields{}, meta, q); !errors.Is(err, errBadFilter) {
		t.Fatalf("err = %v; want errBadFilter", err)
	}
}

// TestGateSearchQuery_CapsProperties: a search names at most maxSortKeys
// distinct properties, and a repeated term counts once, so the gate's work
// is bounded by types × maxSortKeys whatever the query length.
func TestGateSearchQuery_CapsProperties(t *testing.T) {
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{"ticket": {}, "feature": {}}}
	var many strings.Builder
	for i := range maxSortKeys + 1 {
		fmt.Fprintf(&many, " prop:p%d=x", i)
	}
	if _, err := gateSearchQuery(context.Background(), gateFields{}, meta, many.String()); !errors.Is(err, errBadFilter) {
		t.Fatalf("%d distinct properties: err = %v; want errBadFilter", maxSortKeys+1, err)
	}
	repeated := strings.Repeat(" prop:title=x", 100_000)
	start := time.Now()
	if _, err := gateSearchQuery(context.Background(), gateFields{}, meta, repeated); err != nil {
		t.Fatalf("one property repeated: %v", err)
	}
	t.Logf("gate on a %d-byte query of one repeated term: %v", len(repeated), time.Since(start))
}

// TestSearchFieldGate_TypeParamAndGroupBy covers the handler's own `type`
// prefix and a grouped search: both are refused before any read.
func TestSearchFieldGate_TypeParamAndGroupBy(t *testing.T) {
	app, d := buildFieldPolicyApp(t, listGateACL)
	seedListGateTickets(app)
	for _, q := range []string{
		url.QueryEscape("status:bravo-secret") + "&type=ticket",
		url.QueryEscape("type:ticket sort:status") + "&group_by=title",
	} {
		_, rec := searchAs(aliceCtx(), t, app, d, q)
		assertUnreadablePropertyRejected(t, rec, "status")
	}
}

// executeQueryCallers is every file that may call executeQuery,
// executeQueryWith or executeQueryCut, which take a raw query string, and
// why its query needs no gate there. A new caller of a caller-written query
// must take a gatedSearchQuery instead.
var executeQueryCallers = map[string]string{
	"queryservice.go":        "the query service itself; searchPage passes a gatedSearchQuery's text",
	"searchgroups.go":        "searchGroups passes a gatedSearchQuery's text",
	"entity_read_handler.go": "resolveScope passes a gatedSearchQuery's text",
	"nextaction.go":          "next-action queries are operator config, warned at load",
}

// TestExecuteQueryCallers pins the callers of the raw-string search readers
// to executeQueryCallers, so a new edge cannot reach them with an unchecked
// caller query (BUG-BINAR2).
func TestExecuteQueryCallers(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch sel.Sel.Name {
			case "executeQuery", "executeQueryWith", "executeQueryCut":
				if _, allowed := executeQueryCallers[name]; !allowed {
					t.Errorf("%s: %s outside executeQueryCallers; take a gatedSearchQuery for a caller's query",
						fset.Position(sel.Pos()), sel.Sel.Name)
				}
			}
			return true
		})
	}
}

// TestListGate_AsOfUsesHistoricalRule pins the as-of rule (BUG-BINAR2): on an as-of read the
// list gate and a query's own sort judge a field by the historical rule its
// redaction uses, so a field shown live but hidden in the past rows is
// refused or replaced.
func TestListGate_AsOfUsesHistoricalRule(t *testing.T) {
	fields := gateFields{past: map[[2]string]bool{{"ticket", "status"}: true}}
	live := context.Background()
	asOf := affordances.WithHistoricalSubject(live)
	for _, q := range []url.Values{{"filter[status]": {"x"}}, {"sort": {"-status"}}} {
		if _, err := gateListQuery(live, fields, nil, "ticket", nil, q); err != nil {
			t.Errorf("live %v: %v; want it served", q, err)
		}
		if _, err := gateListQuery(asOf, fields, nil, "ticket", nil, q); !errors.Is(err, errPropertyNotVisible) {
			t.Errorf("as-of %v: err = %v; want property_not_visible", q, err)
		}
	}
	for _, tc := range []struct {
		asOf bool
		want []string
	}{{false, nil}, {true, []string{"status"}}} {
		ctx := live
		if tc.asOf {
			ctx = asOf
		}
		expanded := url.Values{"sort": {"status"}}
		if got := replaceHiddenSort(ctx, fields, []string{"ticket"}, url.Values{}, expanded); !slices.Equal(got, tc.want) {
			t.Errorf("as-of %v: replaceHiddenSort = %v; want %v", tc.asOf, got, tc.want)
		}
	}
}
