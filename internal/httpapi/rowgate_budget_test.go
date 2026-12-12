package httpapi

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	entitypkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// rowGateBudgetTypes are the fixture's types: alice reads project and task
// through relations she owns, and note through a global grant.
var rowGateBudgetTypes = []string{"project", "task", "note"}

// rowGateBudgetFixture seeds n rows cycling through rowGateBudgetTypes, of
// which alice owns every even one, and returns them with a counting store
// and alice's ctx carrying the production read gate.
func rowGateBudgetFixture(t *testing.T, n int) ([]*entitypkg.Entity, *storetest.Counting, context.Context) {
	t.Helper()
	ctx := context.Background()
	base := memstore.New()
	if err := base.CreateEntity(ctx, &entitypkg.Entity{ID: "alice", Type: "user"}); err != nil {
		t.Fatal(err)
	}
	var rows []*entitypkg.Entity
	for i := range n {
		e := &entitypkg.Entity{ID: fmt.Sprintf("E-%03d", i), Type: rowGateBudgetTypes[i%len(rowGateBudgetTypes)]}
		if err := base.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
		if i%2 == 0 && e.Type != "note" {
			if _, err := base.CreateRelation(ctx, entitypkg.RelationKey{From: "alice", Type: "owns", To: e.ID}, nil); err != nil {
				t.Fatal(err)
			}
		}
		rows = append(rows, e)
	}
	st := storetest.NewCounting(base)
	d := mustNewACL(t, &acl.Policy{
		Roles: map[string]acl.RoleDef{
			"owner":  {Read: []string{"project", "task"}},
			"reader": {Read: []string{"note"}},
		},
		Assignments:   map[string]string{"alice": "reader"},
		RoleRelations: map[string]acl.RoleRelationDef{"owns": {Confers: "owner"}},
	}, st)
	gctx := gateCtxFor(principalCtx("alice"), t, d)
	if _, ok := readGateFromContext(gctx).(visibility.BatchRowGate); !ok {
		t.Fatal("the request's read gate does not answer in one batch")
	}
	return rows, st, gctx
}

// wantReadable is whether alice may read row i of the fixture.
func wantReadable(e *entitypkg.Entity, i int) bool { return e.Type == "note" || i%2 == 0 }

// The httpapi read paths ask the row gate in one store call for
// rows of two relation-scoped types and one global type, whatever the
// number of rows.
func TestRowGate_HTTPAPIOneStoreCall(t *testing.T) {
	calls := map[string]map[int]int{}
	measure := func(op string, n int, st *storetest.Counting, run func() int, want int) {
		t.Helper()
		st.Reset()
		got := run()
		assertOneGateCall(t, st)
		if calls[op] == nil {
			calls[op] = map[int]int{}
		}
		calls[op][n] = st.Cost().Calls
		if got != want {
			t.Errorf("n=%d: %s kept %d, want %d", n, op, got, want)
		}
	}
	for _, n := range []int{10, 50} {
		rows, st, ctx := rowGateBudgetFixture(t, n)
		want := 0
		for i, e := range rows {
			if wantReadable(e, i) {
				want++
			}
		}

		measure("filterVisible", n, st, func() int { return len(visibleReader{}.filterVisible(ctx, rows)) }, want)

		metas := make([]store.VersionMeta, len(rows))
		ids := make([]string, len(rows))
		byID := make(map[string]*entitypkg.Entity, len(rows))
		conflicts := make([]conflictIdentity, len(rows))
		for i, e := range rows {
			metas[i].Origin = store.Origin{Source: e.ID, SourceType: e.Type}
			ids[i] = e.ID
			byID[e.ID] = e
			conflicts[i] = conflictIdentity{rows: []*entitypkg.Entity{e}}
		}
		measure("gateOriginSources", n, st, func() int {
			return len(gateOriginSources(ctx, readGateFromContext(ctx), metas))
		}, want)
		h := &viewsHandler{store: st}
		measure("readableViewIDs", n, st, func() int {
			return len(h.readableViewIDs(ctx, ids, viewWorld{scope: store.TrivialScope()}))
		}, want)
		measure("gateLoadedEntities", n, st, func() int {
			if err := h.gateLoadedEntities(ctx, ids, byID); err != nil {
				t.Fatal(err)
			}
			return len(byID)
		}, want)
		measure("conflictsReadable", n, st, func() int {
			ok, err := conflictsReadable(ctx, visibleReader{}, conflicts)
			if err != nil {
				t.Fatal(err)
			}
			return len(slices.DeleteFunc(ok, func(b bool) bool { return !b }))
		}, want)
	}
	for op, byN := range calls {
		if byN[10] != byN[50] {
			t.Errorf("%s: store calls grow with the rows: %d at 10, %d at 50", op, byN[10], byN[50])
		}
	}
}

// assertOneGateCall fails t unless st saw one batched row-gate call and no
// per-type one.
func assertOneGateCall(t *testing.T, st *storetest.Counting) {
	t.Helper()
	if c := st.Calls(); c["MatchingFaces"] != 0 || c["MatchingFacesBatch"] != 1 {
		t.Errorf("row gate store calls = %s, want one MatchingFacesBatch and no MatchingFaces", st)
	}
}
