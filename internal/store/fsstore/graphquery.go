package fsstore

import (
	"context"
	"iter"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/graphquerynaive"
)

// GraphQuery delegates to the shared naive implementation. An
// index-backed implementation that exploits fsstore's by-from /
// by-to relation indexes (once added) is a natural follow-up.
func (s graphReads) GraphQuery(ctx context.Context, q store.GraphQuery) iter.Seq2[*entity.Entity, error] {
	return graphquerynaive.Run(ctx, s, q)
}

// GraphCount currently delegates to the shared naive implementation.
func (s graphReads) GraphCount(ctx context.Context, q store.GraphQuery) (matched, total int, err error) {
	return graphquerynaive.Count(ctx, s, q)
}

// MatchingFaces delegates to the shared naive implementation.
func (s graphReads) MatchingFaces(
	ctx context.Context, q store.GraphQuery, ids []string,
) (map[string][]entity.Face, error) {
	return graphquerynaive.MatchingFaces(ctx, s, q, ids)
}

// MatchingFacesBatch answers each probe with MatchingFaces; see
// [store.GraphQueryer.MatchingFacesBatch].
func (s graphReads) MatchingFacesBatch(
	ctx context.Context, probes []store.FaceProbe,
) ([]map[string][]entity.Face, error) {
	return store.MatchingFacesEach(ctx, s, probes)
}
