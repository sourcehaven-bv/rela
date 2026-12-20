package storetest

import (
	"testing"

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
