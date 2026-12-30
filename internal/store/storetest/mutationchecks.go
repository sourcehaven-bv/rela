package storetest

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// runVisibleSequence compares three readers after each mutation: a reader
// with all fields, a reader whose code grant follows an edge, and one with
// no grant. A stale hit also fails the test after a row changes or disappears.
func runVisibleSequence(t *testing.T, f VisibleSearchFactory) {
	t.Helper()
	s, _, vs := f(t)
	held := store.RelationPredicate{Endpoints: []string{"alice"}, OfTypes: []string{"owns"}}
	owner := &search.FieldScope{Gated: []string{"code"}, Grants: []search.FieldGrant{
		{Fields: []string{"code"}, When: &store.GraphQuery{Related: []store.DirectedRelation{{Incoming: true, Pred: held}}}},
	}}
	hidden := &search.FieldScope{Gated: []string{"code"}}
	runMutations(t, s, func(t *testing.T, _ store.Store, rows []sequenceRow, ids []string, _ int) {
		t.Helper()
		for _, status := range []string{"open", "done"} {
			q := search.Query{Text: "seqtoken" + status, World: store.TrivialScope()}
			all, linked := []string{}, []string{}
			for i, row := range rows {
				if row.exists && row.status == status {
					all = append(all, ids[i])
					if row.linked {
						linked = append(linked, ids[i])
					}
				}
			}
			check := func(fields *search.FieldScope, want []string) {
				t.Helper()
				scope := map[string]search.TypeScope{"ticket": {AllowAll: true, Fields: fields}}
				requireSameIDSet(t, want, collectHits(t, vs.SearchVisible(t.Context(), q, scope)))
			}
			check(nil, all)
			check(owner, linked)
			check(hidden, []string{})
			scope := map[string]search.TypeScope{"ticket": {Query: &store.GraphQuery{HasInbound: &held}}}
			requireSameIDSet(t, linked, collectHits(t, vs.SearchVisible(t.Context(), q, scope)))
		}
	})
}

// runVersionSequence interleaves independent lineages. Each original id
// is reused after a rename. Deleting the renamed row must preserve its
// history without joining the replacement's snapshots to that lineage.
func runVersionSequence(t *testing.T, v store.VersionService) {
	t.Helper()
	rng := rand.New(rand.NewPCG(sequenceSeed, 2))
	histories := map[string][]store.VersionInput{}
	for step, action := range []struct {
		op      store.VersionOp
		renamed bool
	}{
		{store.VersionOpCreate, false}, {store.VersionOpUpdate, false}, {store.VersionOpRename, true},
		{store.VersionOpCreate, false}, {store.VersionOpUpdate, true}, {store.VersionOpDelete, true},
		{store.VersionOpCreate, true},
	} {
		op := action.op
		for _, i := range rng.Perm(sequenceSize) {
			original := fmt.Sprintf("TKT-%d", i)
			renamed := fmt.Sprintf("ARCH-%d", i)
			id := original
			if action.renamed {
				id = renamed
			}
			in := store.VersionInput{EntityID: id, Type: "ticket", Op: op, Content: fmt.Sprintf("row-%d-step-%d", i, step)}
			if op == store.VersionOpCreate && action.renamed {
				history := histories[id]
				in.Content = history[len(history)-1].Content
			}
			if op == store.VersionOpRename {
				in.PrevID = original
				histories[id] = histories[original]
				delete(histories, original)
			}
			t.Logf("seed=%d step=%d op=%s id=%s", sequenceSeed, step, op, id)
			writeVersion(t, v, in)
			histories[id] = append(histories[id], in)
			for _, key := range []string{original, renamed} {
				if history, ok := histories[key]; ok {
					checkLineage(t, v, key, history)
				}
			}
		}
	}
}

func checkLineage(t *testing.T, v store.VersionService, id string, want []store.VersionInput) {
	t.Helper()
	ref, err := entity.ParseRef(id)
	require.NoError(t, err)
	versions, err := v.ListVersions(t.Context(), ref)
	require.NoError(t, err)
	require.Len(t, versions, len(want), id)
	for i, in := range want {
		require.Equal(t, i+1, versions[i].Version)
		require.Equal(t, in.Op, versions[i].Op)
		snap, err := v.GetVersion(t.Context(), ref, i+1)
		require.NoError(t, err)
		require.Equal(t, in.Content, snap.Content)
	}
}
