package memstore

import (
	"context"
	"iter"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/graphquerynaive"
)

// GraphQuery delegates to the shared naive implementation; memstore
// has no index advantage over the generic algorithm.
func (m graphReads) GraphQuery(ctx context.Context, q store.GraphQuery) iter.Seq2[*entity.Entity, error] {
	return graphquerynaive.Run(ctx, m, q)
}

// GraphCount delegates to the shared naive implementation.
func (m graphReads) GraphCount(ctx context.Context, q store.GraphQuery) (matched, total int, err error) {
	return graphquerynaive.Count(ctx, m, q)
}

// MatchingFaces delegates to the shared naive implementation.
func (m graphReads) MatchingFaces(
	ctx context.Context, q store.GraphQuery, ids []string,
) (map[string][]entity.Face, error) {
	return graphquerynaive.MatchingFaces(ctx, m, q, ids)
}

// MatchingFacesBatch answers each probe with MatchingFaces; see
// [store.GraphQueryer.MatchingFacesBatch].
func (m graphReads) MatchingFacesBatch(
	ctx context.Context, probes []store.FaceProbe,
) ([]map[string][]entity.Face, error) {
	return store.MatchingFacesEach(ctx, m, probes)
}
