package store

import (
	"context"
	"iter"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// ViewReads is what access rules and conditions read from a store: single
// relations, relation lists and graph queries.
type ViewReads interface {
	GraphQueryer
	GetRelation(ctx context.Context, k entity.RelationKey) (*entity.Relation, error)
	ListRelations(ctx context.Context, q RelationQuery) iter.Seq2[*entity.Relation, error]
}

type readsViewKey struct{}

// ContextReadsView marks ctx so that a [ReadsView] store reads on the
// transaction view ctx carries. A writer sets it once its own writes must
// count for the access rules and conditions it asks next. Without the mark
// those read the state from before the transaction.
func ContextReadsView(ctx context.Context) context.Context {
	return context.WithValue(ctx, readsViewKey{}, true)
}

// ContextReadsOuter undoes [ContextReadsView], for a question about the state
// from before the transaction.
func ContextReadsOuter(ctx context.Context) context.Context {
	return context.WithValue(ctx, readsViewKey{}, false)
}

// ReadsView returns reads on st, or on the open transaction's view when
// the ctx of the call carries one and is marked by [ContextReadsView].
//
// Nil: accepted, and returned as nil, so a constructor still rejects it.
func ReadsView(st ViewReads) ViewReads {
	if st == nil {
		return nil
	}
	return viewReads{st}
}

type viewReads struct{ outer ViewReads }

func (r viewReads) on(ctx context.Context) ViewReads {
	if marked, _ := ctx.Value(readsViewKey{}).(bool); marked {
		if view := TxView(ctx); view != nil {
			return view
		}
	}
	return r.outer
}

func (r viewReads) GetRelation(ctx context.Context, k entity.RelationKey) (*entity.Relation, error) {
	return r.on(ctx).GetRelation(ctx, k)
}

func (r viewReads) ListRelations(ctx context.Context, q RelationQuery) iter.Seq2[*entity.Relation, error] {
	return r.on(ctx).ListRelations(ctx, q)
}

func (r viewReads) GraphQuery(ctx context.Context, q GraphQuery) iter.Seq2[*entity.Entity, error] {
	return r.on(ctx).GraphQuery(ctx, q)
}

func (r viewReads) GraphCount(ctx context.Context, q GraphQuery) (matched, total int, err error) {
	return r.on(ctx).GraphCount(ctx, q)
}

func (r viewReads) MatchingFaces(
	ctx context.Context, q GraphQuery, ids []string,
) (map[string][]entity.Face, error) {
	return r.on(ctx).MatchingFaces(ctx, q, ids)
}

func (r viewReads) MatchingFacesBatch(
	ctx context.Context, probes []FaceProbe,
) ([]map[string][]entity.Face, error) {
	return r.on(ctx).MatchingFacesBatch(ctx, probes)
}
