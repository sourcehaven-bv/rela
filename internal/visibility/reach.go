package visibility

import (
	"context"

	"github.com/Sourcehaven-BV/rela/internal/rollup"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Reach returns the ids of the entities of rowType that the walk along
// visits from source, in the reader's world (TKT-EEPNKCM). It is the walk
// of an `along:` roll-up with the same gates: every entity the walk reaches
// is gated by the reader's read query for its type, so an entity the reader
// cannot read is not visited and the walk does not go on through it. An
// entity of rowType is in the result when the walk reaches it at a node of
// rowType; the source itself never is.
//
// overCap reports a walk over its row or hop cap ([store.AlongRowCap],
// [store.AlongHopCap]); ids is then nil, never a truncated set. The ids
// only narrow a gated read: the caller still gates and redacts every row.
// The walk is one store call; on postgres and SQLite one statement.
//
// Nil: a nil Rollups or a nil along reaches nothing.
func (r *Rollups) Reach(
	ctx context.Context, along *rollup.Along, source, rowType string, world store.WorldScope,
) (ids []string, overCap bool, err error) {
	if r == nil || along == nil || len(along.Segments) == 0 {
		return nil, false, nil
	}
	gates, err := r.alongGates(ctx, along, world)
	if err != nil {
		return nil, false, err
	}
	if _, readable := gates[rowType]; !readable {
		return nil, false, nil
	}
	col := rollup.Column{Along: along}
	counts := map[string]store.Cond{rowType: store.AndCond()}
	res, err := store.Rollup(ctx, r.st, alongQuery(col, []string{source}, gates, counts, true, r.rowCap))
	if err != nil {
		return nil, false, err
	}
	got := res[source]
	if got.OverCap {
		return nil, true, nil
	}
	seen := make(map[string]bool, len(got.Visits))
	for _, v := range got.Visits {
		if v.Type == rowType && !seen[v.ID] {
			seen[v.ID] = true
			ids = append(ids, v.ID)
		}
	}
	return ids, false, nil
}
