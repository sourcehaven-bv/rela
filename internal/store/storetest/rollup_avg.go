package storetest

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

// runRollupAvgTests pins [store.RollupAvg], run from [RunRollupTests]: the
// sum of the values read divided by their number, with Places digits,
// rounded half away from zero, and a mean that rounds to zero has no sign.
// A value that is not read does not count; a source with none has no value.
func runRollupAvgTests(t *testing.T, f Factory) {
	t.Helper()
	world := store.InWorld(store.TrivialScope())
	evidence := func() store.GraphQuery { return store.GraphQuery{EntityType: "evidence", Faces: world} }
	s := f(t)
	seedGraphQueryEntities(t, s, "risk", "RSK-1", "RSK-2", "RSK-3", "RSK-4", "RSK-5", "RSK-6")
	for id, v := range map[string]any{
		"EV-1": "12.50", "EV-2": 1.5, "EV-3": 3, "EV-4": "+2", "EV-5": "abc", "EV-6": []any{"1"},
		"EV-7": "0.1", "EV-8": "0.2", "EV-9": "-0.30", "EV-10": 1, "EV-11": 0, "EV-12": -2, "EV-13": 0,
		"EV-14": "-0.001",
	} {
		seedEntityWithProps(t, s, "evidence", id, map[string]any{"score": v})
	}
	edges := map[string][]string{
		"RSK-1": {"EV-1", "EV-2", "EV-3", "EV-4", "EV-5", "EV-6"},
		"RSK-2": {"EV-7", "EV-8", "EV-9"},
		"RSK-3": {"EV-5"},
		"RSK-4": {"EV-10", "EV-11", "EV-3"},
		"RSK-5": {"EV-11", "EV-12", "EV-13"},
		"RSK-6": {"EV-14"},
	}
	for src, evs := range edges {
		for _, ev := range evs {
			mustRel(t, s, src, "evidenced-by", ev)
		}
	}
	sources := []string{"RSK-1", "RSK-2", "RSK-3", "RSK-4", "RSK-5", "RSK-6"}
	requireRollup(t, s, store.RollupQuery{
		Related: evidence(), Relation: "evidenced-by", Sources: sources,
		Func: store.RollupAvg, Value: "score", Decimal: true, Places: 4,
	}, map[string]store.RollupResult{
		"RSK-1": {Count: 6, Value: "4.7500"},
		"RSK-2": {Count: 3, Value: "0.0000"},
		"RSK-3": {Count: 1},
		"RSK-4": {Count: 3, Value: "1.3333"},
		"RSK-5": {Count: 3, Value: "-0.6667"},
		"RSK-6": {Count: 1, Value: "-0.0010"},
	})
	requireRollup(t, s, store.RollupQuery{
		Related: evidence(), Relation: "evidenced-by", Sources: []string{"RSK-6"},
		Func: store.RollupAvg, Value: "score", Decimal: true, Places: 2,
	}, map[string]store.RollupResult{"RSK-6": {Count: 1, Value: "0.00"}})
	requireRollup(t, s, store.RollupQuery{
		Related: evidence(), Relation: "evidenced-by", Sources: sources,
		Func: store.RollupAvg, Value: "score", Places: 2,
	}, map[string]store.RollupResult{
		"RSK-6": {Count: 1},
		"RSK-1": {Count: 6, Value: "3.00"},
		"RSK-2": {Count: 3},
		"RSK-3": {Count: 1},
		"RSK-4": {Count: 3, Value: "1.33"},
		"RSK-5": {Count: 3, Value: "-0.67"},
	})
}

// runRollupAvgEdgeTests pins the avg edges: a Require that drops a row
// shrinks the count, int64 extremes stay exact, an exact tie rounds away
// from zero, and Places is refused off avg and outside its range.
func runRollupAvgEdgeTests(t *testing.T, f Factory) {
	t.Helper()
	world := store.InWorld(store.TrivialScope())
	evidence := store.GraphQuery{EntityType: "evidence", Faces: world}
	s := f(t)
	seedGraphQueryEntities(t, s, "risk", "RSK-1", "RSK-2", "RSK-3", "RSK-4", "RSK-5")
	for id, p := range map[string]map[string]any{
		"EV-1": {"score": "1.00", "status": "geldig"},
		"EV-2": {"score": "2.00", "status": "geldig"},
		"EV-3": {"score": "9.00", "status": "verlopen"},
		"EV-4": {"score": int64(math.MaxInt64)},
		"EV-5": {"score": int64(math.MaxInt64)},
		"EV-6": {"score": int64(math.MinInt64)},
		"EV-7": {"score": "0.125"},
		"EV-8": {"score": "-0.125"},
	} {
		seedEntityWithProps(t, s, "evidence", id, p)
	}
	for src, evs := range map[string][]string{
		"RSK-1": {"EV-1", "EV-2", "EV-3"}, "RSK-2": {"EV-4", "EV-5"}, "RSK-3": {"EV-6"}, "RSK-4": {"EV-7"},
		"RSK-5": {"EV-8"},
	} {
		for _, ev := range evs {
			mustRel(t, s, src, "evidenced-by", ev)
		}
	}
	geldig := &store.GraphQuery{Props: []store.PropPredicate{
		{Property: "status", Op: store.PropEqual, Value: "geldig", Scalar: true},
	}}
	requireRollup(t, s, store.RollupQuery{
		Related: evidence, Relation: "evidenced-by", Sources: []string{"RSK-1"},
		Func: store.RollupAvg, Value: "score", Decimal: true, Places: 2,
		Require: []store.RowCondition{{Any: []*store.GraphQuery{geldig}}},
	}, map[string]store.RollupResult{"RSK-1": {Count: 2, Value: "1.50"}})
	requireRollup(t, s, store.RollupQuery{
		Related: evidence, Relation: "evidenced-by", Sources: []string{"RSK-2", "RSK-3"},
		Func: store.RollupAvg, Value: "score", Places: 2,
	}, map[string]store.RollupResult{
		"RSK-2": {Count: 2, Value: "9223372036854775807.00"},
		"RSK-3": {Count: 1, Value: "-9223372036854775808.00"},
	})
	requireRollup(t, s, store.RollupQuery{
		Related: evidence, Relation: "evidenced-by", Sources: []string{"RSK-4", "RSK-5"},
		Func: store.RollupAvg, Value: "score", Decimal: true, Places: 2,
	}, map[string]store.RollupResult{
		"RSK-5": {Count: 1, Value: "-0.13"},
		"RSK-4": {Count: 1, Value: "0.13"},
	})
	for name, q := range map[string]store.RollupQuery{
		"places_negative": {Func: store.RollupAvg, Places: -1},
		"places_too_many": {Func: store.RollupAvg, Places: store.MaxRollupPlaces + 1},
		"places_on_sum":   {Func: store.RollupSum, Places: 2},
	} {
		q.Related, q.Relation, q.Value, q.Sources = evidence, "evidenced-by", "score", []string{"RSK-1"}
		_, err := store.Rollup(ctx(), s, q)
		require.ErrorIs(t, err, store.ErrInvalidQuery, name)
	}
}
