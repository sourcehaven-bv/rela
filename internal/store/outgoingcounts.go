package store

import (
	"context"
	"iter"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// RelationLister is the one read [OutgoingCounts] needs.
type RelationLister interface {
	ListRelations(ctx context.Context, q RelationQuery) iter.Seq2[*entity.Relation, error]
}

// OutgoingCounts tallies, for each ref, its outgoing edges by relation type,
// counting an edge only when [entity.Ref.OwnsEdge] says the row owns it. It
// reads the edges of every distinct id in ONE query, whatever the tail, and
// tallies per ref in Go. A ref with no edge maps to an empty map. The first
// store error is returned; no partial result is. The returned maps belong to
// the caller's read only: callers must not mutate them.
func OutgoingCounts(ctx context.Context, r RelationLister, refs []entity.Ref) (map[entity.Ref]map[string]int, error) {
	out := make(map[entity.Ref]map[string]int, len(refs))
	facesOf := map[string][]entity.Ref{}
	for _, ref := range refs {
		if _, seen := out[ref]; seen {
			continue
		}
		out[ref] = map[string]int{}
		facesOf[ref.ID] = append(facesOf[ref.ID], ref)
	}
	if len(facesOf) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(facesOf))
	for id := range facesOf {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for rel, err := range r.ListRelations(ctx, RelationQuery{EntityIDs: ids, Direction: DirectionOutgoing}) {
		if err != nil {
			return nil, err
		}
		if rel == nil {
			continue
		}
		for _, ref := range facesOf[rel.From] {
			if ref.OwnsEdge(rel) {
				out[ref][rel.Type]++
			}
		}
	}
	return out, nil
}

// OutgoingCountsOf is [OutgoingCounts] for one row.
func OutgoingCountsOf(ctx context.Context, r RelationLister, ref entity.Ref) (map[string]int, error) {
	counts, err := OutgoingCounts(ctx, r, []entity.Ref{ref})
	if err != nil {
		return nil, err
	}
	return counts[ref], nil
}
