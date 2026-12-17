package visibility

import (
	"context"

	"github.com/Sourcehaven-BV/rela/internal/rollup"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Reach returns readable rowType IDs visited from source, excluding source.
// The walk stops at unreadable entities. Callers still gate and redact rows.
// Exceeding the row or hop cap returns nil IDs and overCap, never partial results.
//
// Nil: a nil Rollups or an empty walk reaches nothing.
func (r *Rollups) Reach(
	ctx context.Context, steps []rollup.Segment, depth int,
	source, rowType string, world store.WorldScope,
) (ids []string, overCap bool, err error) {
	if r == nil || len(steps) == 0 {
		return nil, false, nil
	}
	along := &rollup.Along{Segments: steps, MaxDepth: depth}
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
