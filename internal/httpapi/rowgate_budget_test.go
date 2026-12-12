package httpapi

import (
	"context"
	"fmt"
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

// filterVisible and gateOriginSources ask the row gate in one store call for
// rows of two relation-scoped types and one global type, whatever the
// number of rows.
func TestRowGate_HTTPAPIOneStoreCall(t *testing.T) {
	calls := map[string]map[int]int{"filterVisible": {}, "gateOriginSources": {}}
	for _, n := range []int{10, 50} {
		rows, st, ctx := rowGateBudgetFixture(t, n)
		want := 0
		for i, e := range rows {
			if wantReadable(e, i) {
				want++
			}
		}

		st.Reset()
		kept := visibleReader{}.filterVisible(ctx, rows)
		assertOneGateCall(t, st)
		calls["filterVisible"][n] = st.Cost().Calls
		if len(kept) != want {
			t.Errorf("n=%d: filterVisible kept %d, want %d", n, len(kept), want)
		}

		metas := make([]store.VersionMeta, len(rows))
		for i, e := range rows {
			metas[i].Origin = store.Origin{Source: e.ID, SourceType: e.Type}
		}
		st.Reset()
		shown := gateOriginSources(ctx, readGateFromContext(ctx), metas)
		assertOneGateCall(t, st)
		calls["gateOriginSources"][n] = st.Cost().Calls
		if len(shown) != want {
			t.Errorf("n=%d: gateOriginSources showed %d, want %d", n, len(shown), want)
		}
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
