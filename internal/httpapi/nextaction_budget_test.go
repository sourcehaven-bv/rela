package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/nextaction"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// nextActionQueryBudget is the store reads of one next-action resolve with
// one query source matching every ticket: one window of candidates, and the
// two membership reads that resolve the principal's roles.
const nextActionQueryBudget = 3

// nextActionQueryOp resolves a query source that matches every ticket,
// padding included, so a read of the whole match grows with the store.
var nextActionQueryOp budgetOp = func(t *testing.T, app *App, d *acl.Declarative, ctx context.Context) {
	t.Helper()
	withNextActions(t, app,
		[]dataentryconfig.NextActionBand{{ID: "work"}},
		map[string]dataentryconfig.NextActionSource{
			"tickets": {Band: "work", Query: "type:ticket", Suggest: "{title} needs a look"},
		})
	got, code := getNextAction(gateCtxFor(ctx, t, d), t, app)
	require.Equal(t, http.StatusOK, code)
	require.NotNil(t, got.Suggestion)
	require.Equal(t, "tickets", got.Suggestion.Source)
}

// TestNextActionBudget_QuerySourceReadsAWindow pins TKT-CKLZMWB: a query
// source reads the candidates the engine keeps, not every match. At scale 5
// the postgres scale run read 28 keyset pages of critical tasks per resolve,
// of which the engine kept 20.
func TestNextActionBudget_QuerySourceReadsAWindow(t *testing.T) {
	c, detail := readsFor(t, nextActionQueryOp)
	assertBudget(t, "next-action query source", c, nextActionQueryBudget, detail)
}

// seedNumberedTickets seeds n tickets TKT-0001.. with status(i) as status.
func seedNumberedTickets(app *App, n int, status func(i int) string) {
	for i := 1; i <= n; i++ {
		seedEntity(app, &entity.Entity{
			ID: fmt.Sprintf("TKT-%04d", i), Type: "ticket",
			Properties: map[string]any{"title": fmt.Sprintf("Ticket %d", i), "status": status(i)},
		})
	}
}

// The suggestion on screen stays on screen when it falls past the window
// the source reads, which happens when candidates are added before it.
func TestNextAction_CurrentPastTheWindowStays(t *testing.T) {
	app := newTestAppV1(t)
	n := 3 * nextaction.DefaultCandidateCap
	seedNumberedTickets(app, n, func(int) string { return "open" })
	withNextActions(t, app,
		[]dataentryconfig.NextActionBand{{ID: "work"}},
		map[string]dataentryconfig.NextActionSource{
			"tickets": {Band: "work", Query: "type:ticket", Suggest: "{title}"},
		})
	current := fmt.Sprintf("TKT-%04d", n)
	got, code := getNextActionAt(aliceCtx(), t, app,
		"/api/v1/_next_action?current_source=tickets&current_entity="+current)
	require.Equal(t, http.StatusOK, code)
	require.NotNil(t, got.Suggestion)
	require.Equal(t, current, got.Suggestion.EntityID)
}

// A filter the store does not apply drops rows after the read, so a window
// may hold no candidates while later rows match. The read goes on until it
// finds them.
func TestNextAction_WindowSkipsRowsTheGoFilterDrops(t *testing.T) {
	app := newTestAppV1(t)
	n := 3 * nextaction.DefaultCandidateCap
	// Only the last three tickets are open. `!=` is not pushed into the
	// store, so the first windows hold only done tickets.
	seedNumberedTickets(app, n, func(i int) string {
		if i > n-3 {
			return "open"
		}
		return "done"
	})
	withNextActions(t, app,
		[]dataentryconfig.NextActionBand{{ID: "work"}},
		map[string]dataentryconfig.NextActionSource{
			"tickets": {Band: "work", Query: "type:ticket prop:status!=done", Suggest: "{title}"},
		})
	got, code := getNextAction(aliceCtx(), t, app)
	require.Equal(t, http.StatusOK, code)
	require.NotNil(t, got.Suggestion)
	require.Contains(t, []string{
		fmt.Sprintf("TKT-%04d", n-2), fmt.Sprintf("TKT-%04d", n-1), fmt.Sprintf("TKT-%04d", n),
	}, got.Suggestion.EntityID)
}

// A suggestion on screen that no longer matches costs no second read when
// the first read was not cut short: a sorted query is read whole already.
func TestNextAction_StaleCurrentOnAWholeReadReadsOnce(t *testing.T) {
	app, counting, d, ctx := newBudgetAppPadded(t, 30, 0, memstore.New(), budgetMeta())
	ctx = gateCtxFor(ctx, t, d)
	const query = "type:ticket sort:title"

	counting.Reset()
	_, err := app.queries.executeQuery(ctx, query)
	require.NoError(t, err)
	once := counting.Cost().Calls

	counting.Reset()
	got, err := app.nextActions.queryCandidates(ctx, query, nil,
		nextaction.Want{First: nextaction.DefaultCandidateCap, Keep: "TKT-GONE"})
	require.NoError(t, err)
	require.Len(t, got, 30)
	require.Equal(t, once, counting.Cost().Calls, counting.String())
}

func entityIDs(es []*entity.Entity) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.ID
	}
	return out
}

// TestFirstN_SameLeadingRowsAsAFullRead pins the claim firstNByTypes makes:
// a read of the first n results returns the first n rows of the full read,
// in the same order, under a role reached through a member-of walk. The
// sqlite and postgres twins run it on the SQL renderings (TKT-LA7R91D).
func TestFirstN_SameLeadingRowsAsAFullRead(t *testing.T) {
	assertFirstNLeadingRows(t, memstore.New())
}

func assertFirstNLeadingRows(t *testing.T, base store.Store) {
	t.Helper()
	const tickets = 60 // odd tickets are done, even tickets open
	app, counting, d, ctx := newBudgetAppPadded(t, tickets, 0, base, budgetMeta())
	ctx = gateCtxFor(ctx, t, d)
	draft, published := entity.Face("draft"), entity.Face("published")
	statuses := []string{"open", "done"}
	for k := 1; k <= 30; k++ {
		i := k * 7 % 31
		id := fmt.Sprintf("FTK-%02d", i)
		faces := map[entity.Face]string{published: statuses[i%2]}
		if i%3 != 0 {
			faces[draft] = statuses[(i/4)%2]
		}
		for face, status := range faces {
			e := &entity.Entity{ID: id, Type: "ticket", Face: face, Properties: map[string]any{
				"title": fmt.Sprintf("Faced %02d %s", 31-i, face), "status": status,
			}}
			require.NoError(t, counting.CreateEntity(context.Background(), e))
		}
	}
	for _, id := range []string{"TKT-9003", "TKT-9001", "TKT-9002"} {
		e := &entity.Entity{ID: id, Type: "ticket", Properties: map[string]any{"title": "A " + id, "status": "blocked"}}
		require.NoError(t, counting.CreateEntity(context.Background(), e))
	}
	ranked := withWorld(ctx, worldHandle{name: "rv", scope: store.NewWorldScope(map[string]store.TypeResolution{
		"ticket": {Chain: []entity.Face{draft, published}, Fallback: store.FallbackExclude},
	})})

	for _, tc := range []struct {
		name   string
		ranked bool
		query  string
		n      int
	}{
		{"prefix of one type", false, "type:ticket", 20},
		{"filter pushed into the store", false, "type:ticket prop:status=open", 20},
		{"filter applied in Go only", false, "type:ticket prop:status!=done", 20},
		{"first type runs out", false, "type:feature,ticket", 8},
		{"fewer matches than n", false, "type:feature", 20},
		{"sparse match reaches the unbounded read", false, "type:ticket prop:status!=open prop:status!=done", 2},
		{"faced type under a ranked world", true, "type:ticket", 12},
		{"faced type with a pushed filter", true, "type:ticket prop:status=open", 6},
		{"faced type with a Go-only filter", true, "type:ticket prop:status!=done", 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			qctx := ctx
			if tc.ranked {
				qctx = ranked
			}
			full, err := app.queries.executeQuery(qctx, tc.query)
			require.NoError(t, err)
			got, cut, err := app.queries.executeQueryCut(qctx, tc.query, queryOptions{firstN: tc.n})
			require.NoError(t, err)

			want := full[:min(tc.n, len(full))]
			require.NotEmpty(t, want)
			require.Equal(t, entityIDs(want), entityIDs(got))
			require.Equal(t, entityFaces(want), entityFaces(got))
			require.Equal(t, len(full) >= tc.n, cut, "cut reports that the read stopped at n")
		})
	}
}

func entityFaces(es []*entity.Entity) []entity.Face {
	out := make([]entity.Face, len(es))
	for i, e := range es {
		out[i] = e.Face
	}
	return out
}

// TestFirstN_CountsAfterTheRowGate pins that a windowed read is gated in the
// store query: hidden rows are never returned and do not take a place among
// the first n. Alice reads only the tickets of the project she edits, which
// are every other ticket in id order.
func TestFirstN_CountsAfterTheRowGate(t *testing.T) {
	app := newTestAppV1(t)
	seedEntity(app, &entity.Entity{ID: "alice", Type: "person", Properties: map[string]any{"title": "Alice"}})
	seedEntity(app, &entity.Entity{ID: "PRJ-42", Type: "project", Properties: map[string]any{"title": "Granted"}})
	seedEntity(app, &entity.Entity{ID: "PRJ-9", Type: "project", Properties: map[string]any{"title": "Hidden"}})
	seedRelation(app, entity.NewRelation("alice", "editor-of", "PRJ-42"))
	const tickets = 3 * nextaction.DefaultCandidateCap
	var visible []string
	for i := 1; i <= tickets; i++ {
		id := fmt.Sprintf("TKT-%04d", i)
		seedEntity(app, &entity.Entity{ID: id, Type: "ticket", Properties: map[string]any{"title": id}})
		project := "PRJ-9"
		if i%2 == 1 {
			project = "PRJ-42"
			visible = append(visible, id)
		}
		seedRelation(app, entity.NewRelation(id, "belongs-to", project))
	}
	d := mustNewACL(t, &acl.Policy{
		Roles:               map[string]acl.RoleDef{"editor": {Read: []string{"ticket"}}},
		RoleRelations:       map[string]acl.RoleRelationDef{"editor-of": {Confers: "editor"}},
		InheritRolesThrough: []string{"belongs-to"},
	}, app.store)
	setTestACL(t, app, d)
	ctx := gateCtxFor(aliceCtx(), t, d)

	n := nextaction.DefaultCandidateCap
	for _, query := range []string{"type:ticket", "type:ticket prop:title!=none"} {
		got, cut, err := app.queries.executeQueryCut(ctx, query, queryOptions{firstN: n})
		require.NoError(t, err)
		require.True(t, cut, query)
		require.Equal(t, visible[:n], entityIDs(got), query)
	}
}

// TestFirstN_SparseMatchReadsBoundedWindows pins the cost of a match the
// store cannot narrow: growing windows, then the rest of the type in one
// read, rather than one read per window to the end of the type.
func TestFirstN_SparseMatchReadsBoundedWindows(t *testing.T) {
	const tickets = 500 // every ticket is open or done, so nothing matches
	app, counting, d, ctx := newBudgetAppPadded(t, tickets, 0, memstore.New(), budgetMeta())
	ctx = gateCtxFor(ctx, t, d)
	counting.Reset()

	got, cut, err := app.queries.executeQueryCut(ctx,
		"type:ticket prop:status!=open prop:status!=done", queryOptions{firstN: nextaction.DefaultCandidateCap})
	require.NoError(t, err)
	require.Empty(t, got)
	require.False(t, cut)
	// Windows of 20, 80 and 320 rows, then the remaining 80 in one read.
	require.Equal(t, maxQueryWindows+1, counting.Calls()["GraphQueryHeaders"], counting.String())
}
