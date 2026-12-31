package storetest

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

const (
	sequenceSeed  = 1229
	sequenceSize  = 6
	sequenceRanks = 3
)

type sequenceRow struct {
	exists, linked bool
	rank           int
	status         string
}

func (r sequenceRow) ticket(id string) *entity.Entity {
	return &entity.Entity{ID: id, Type: "ticket", Properties: map[string]any{
		"code":  "seqtoken" + r.status,
		"title": fmt.Sprintf("rank-%d", r.rank), "status": r.status, "priority": r.rank, "active": r.status == "open",
	}}
}

func sequenceEdge(id string) entity.RelationKey {
	return entity.RelationKey{From: "alice", Type: "owns", To: id}
}

// runGraphSequence compares incremental writes to a reference rebuilt from
// the expected live set after every operation. Rebuilding avoids relying on
// the reference backend's own deletion, unlink or update behavior.
func runGraphSequence(t *testing.T, f Factory) {
	t.Helper()
	runMutations(t, f(t), compareSequence)
}

func runMutations(t *testing.T, s store.Store, check func(*testing.T, store.Store, []sequenceRow, []string, int)) {
	t.Helper()
	seedGraphQueryEntities(t, s, "person", "alice")
	rng := rand.New(rand.NewPCG(sequenceSeed, 1))
	rows := make([]sequenceRow, sequenceSize)
	ids := make([]string, sequenceSize)
	for i := range ids {
		ids[i] = fmt.Sprintf("TKT-%d", i)
	}
	step := 0
	for _, op := range []string{"create", "link", "update", "unlink", "link", "cascade", "create"} {
		for _, i := range rng.Perm(sequenceSize) {
			step++
			id := ids[i]
			t.Logf("seed=%d step=%d op=%s id=%s", sequenceSeed, step, op, id)
			rows[i].apply(t, s, op, id, rng.IntN(sequenceRanks))
			check(t, s, rows, ids, step)
		}
	}
}

func (r *sequenceRow) apply(t *testing.T, s store.Store, op, id string, rank int) {
	t.Helper()
	ctx := t.Context()
	switch op {
	case "create":
		*r = sequenceRow{exists: true, status: "open", rank: rank}
		require.NoError(t, s.CreateEntity(ctx, r.ticket(id)))
	case "update":
		r.status, r.rank = "done", rank
		require.NoError(t, s.UpdateEntity(ctx, r.ticket(id)))
	case "link":
		_, err := s.CreateRelation(ctx, sequenceEdge(id), nil)
		require.NoError(t, err)
		r.linked = true
	case "unlink":
		require.NoError(t, s.DeleteRelation(ctx, sequenceEdge(id)))
		r.linked = false
	case "cascade":
		removed, err := s.DeleteFamily(ctx, id, true)
		require.NoError(t, err)
		require.Len(t, removed.DeletedRelations, 1)
		_, err = s.GetRelation(ctx, sequenceEdge(id))
		require.ErrorIs(t, err, store.ErrNotFound)
		*r = sequenceRow{}
	default:
		t.Fatalf("unexpected operation %q", op)
	}
}

func compareSequence(t *testing.T, s store.Store, rows []sequenceRow, ids []string, step int) {
	t.Helper()
	ref := memstore.New()
	seedGraphQueryEntities(t, ref, "person", "alice")
	for i, row := range rows {
		if !row.exists {
			continue
		}
		require.NoError(t, ref.CreateEntity(t.Context(), row.ticket(ids[i])))
		if row.linked {
			mustRel(t, ref, "alice", "owns", ids[i])
		}
	}
	q := store.GraphQuery{EntityType: "ticket", Faces: store.InWorld(store.TrivialScope()),
		OrderBy: []store.OrderSpec{{Property: "title", Descending: step%2 == 0}}}
	require.Empty(t, diffGraphQuery(t.Context(), ref, s, q, ids), "full result")
	checkSequenceTypes(t, ref, s, q)
	q.Offset, q.Limit = step%sequenceRanks, 2
	require.Empty(t, diffGraphQuery(t.Context(), ref, s, q, ids), "sorted page")
	q.HasInbound = &store.RelationPredicate{Endpoints: []string{"alice"}, OfTypes: []string{"owns"}}
	require.Empty(t, diffGraphQuery(t.Context(), ref, s, q, ids), "owners")
	q.Props = []store.PropPredicate{{Property: "status", Op: store.PropEqual, Value: "open"}}
	require.Empty(t, diffGraphQuery(t.Context(), ref, s, q, ids), "open owned tickets")
}

// checkSequenceTypes permits Go numeric representations of the same JSON
// number but catches accidental coercion to text in the graph query.
func checkSequenceTypes(t *testing.T, ref, s store.Store, q store.GraphQuery) {
	t.Helper()
	for row, err := range s.GraphQuery(t.Context(), q) {
		require.NoError(t, err)
		want, readErr := ref.GetEntity(t.Context(), row.Ref())
		require.NoError(t, readErr)
		expected, marshalErr := json.Marshal(want.Properties)
		require.NoError(t, marshalErr)
		actual, marshalErr := json.Marshal(row.Properties)
		require.NoError(t, marshalErr)
		require.JSONEq(t, string(expected), string(actual), row.ID)
	}
}
