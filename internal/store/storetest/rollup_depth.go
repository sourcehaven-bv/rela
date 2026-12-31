package storetest

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

// runRollupConditionDepthTests pins that every condition a roll-up carries is
// held to [store.MaxRelationDepth]: one level deeper is refused, never cut to
// the cap, and the cap itself is answered. A backend that renders conditions
// inside its own statement must check them itself.
func runRollupConditionDepthTests(t *testing.T, f Factory) {
	t.Helper()
	for name, tc := range map[string]struct {
		seed  func(*testing.T, store.Store)
		query func(depth int) store.RollupQuery
	}{
		"require": {depthSeedEvidence, func(depth int) store.RollupQuery {
			q := depthLatestQuery()
			q.Require = depthRowCondition(depth)
			return q
		}},
		"pick_require": {depthSeedEvidence, func(depth int) store.RollupQuery {
			q := depthLatestQuery()
			q.PickRequire = depthRowCondition(depth)
			return q
		}},
		"along": {depthSeedActions, func(depth int) store.RollupQuery {
			return depthAlongQuery(depth, "ACT-2")
		}},
		"siblings_parent": {depthSeedActions, func(depth int) store.RollupQuery {
			q := siblingsQuery(0, "ACT-2")
			q.Siblings.Parents["project"] = alongNode("project", alongWorld, new(depthCond(depth)))
			return q
		}},
		"siblings_sibling": {depthSeedActions, func(depth int) store.RollupQuery {
			q := siblingsQuery(0, "ACT-2")
			q.Siblings.Siblings["action"] = alongNode("action", alongWorld, new(depthCond(depth)))
			return q
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s := f(t)
			tc.seed(t, s)
			for backend, run := range map[string]func(store.RollupQuery) (map[string]store.RollupResult, error){
				"backend": func(q store.RollupQuery) (map[string]store.RollupResult, error) { return store.Rollup(ctx(), s, q) },
				"generic": func(q store.RollupQuery) (map[string]store.RollupResult, error) {
					return store.RollupGeneric(ctx(), s, q)
				},
			} {
				_, err := run(tc.query(store.MaxRelationDepth + 1))
				require.ErrorIs(t, err, store.ErrInvalidQuery, backend)
				_, err = run(tc.query(store.MaxRelationDepth))
				require.NoError(t, err, backend)
			}
		})
	}
	t.Run("leaf", func(t *testing.T) {
		s := f(t)
		depthSeedActions(t, s)
		candidates := func(depth int) error {
			w := store.RollupLeaf(depthAlongQuery(depth), true)
			_, err := collectIDs(s, store.GraphQuery{EntityType: "action", Faces: alongWorld, Where: &w})
			return err
		}
		require.ErrorIs(t, candidates(store.MaxRelationDepth+1), store.ErrInvalidQuery)
		require.NoError(t, candidates(store.MaxRelationDepth))
	})
}

func depthSeedEvidence(t *testing.T, s store.Store) {
	t.Helper()
	seedGraphQueryEntities(t, s, "risk", "RSK-1")
	seedEntityWithProps(t, s, "evidence", "EV-1", map[string]any{"status": "geldig", "datum": "2026-01-15"})
	mustRel(t, s, "RSK-1", "evidenced-by", "EV-1")
}

func depthSeedActions(t *testing.T, s store.Store) {
	t.Helper()
	seedEntityWithProps(t, s, "project", "PRJ-1", map[string]any{"ordering": "sequential"})
	siblingsSeed(t, s, "PRJ-1", open("ACT-1", 1), open("ACT-2", 2))
}

func depthLatestQuery() store.RollupQuery {
	return store.RollupQuery{
		Related:  store.GraphQuery{EntityType: "evidence", Faces: alongWorld},
		Relation: "evidenced-by", Sources: []string{"RSK-1"},
		Func: store.RollupLatest, Value: "status", By: "datum",
	}
}

func depthAlongQuery(depth int, srcs ...string) store.RollupQuery {
	q := alongHeldQuery(2, alongWorld, srcs...)
	q.Along.Segments[0].Through["project"] = alongNode("project", alongWorld, new(depthCond(depth)))
	return q
}

func depthPredicate(relation string, depth int) store.RelationPredicate {
	return store.RelationPredicate{
		OfTypes: []string{relation}, EntityInheritThrough: []string{"partOf"}, EntityDepth: depth,
	}
}

func depthRowCondition(depth int) []store.RowCondition {
	return []store.RowCondition{{Any: []*store.GraphQuery{{HasInbound: new(depthPredicate("evidenced-by", depth))}}}}
}

func depthCond(depth int) store.Cond {
	return store.RelatedCond(store.DirectedRelation{Incoming: true, Pred: depthPredicate("child_of", depth)})
}
