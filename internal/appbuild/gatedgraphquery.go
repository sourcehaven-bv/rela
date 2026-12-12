package appbuild

import (
	"context"
	"errors"
	"iter"
	"log/slog"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// gatedGraphPage is how many raw rows one gate call filters.
const gatedGraphPage = 256

// errGatedMatchingFaces refuses MatchingFaces on the gated queryer, which
// has no use for it.
var errGatedMatchingFaces = errors.New("appbuild: gated graph query does not answer MatchingFaces")

// GatedGraphQuery returns a [store.GraphQueryer] that yields only the rows
// the principal bound on ctx may read, with hidden fields redacted. Counts
// count those rows. Without an acl.yaml it is the store, as for every other
// gated read. A gate that cannot be built refuses every query.
//
// It runs each query unlimited on the store and filters in pages of rows,
// so it suits bounded background work such as desktop notifications, not a
// list endpoint.
func GatedGraphQuery(s *Services) store.GraphQueryer {
	if s.aclDeclarative == nil {
		return s.store
	}
	gate, err := visibility.NewDeclarativeGate(s.aclDeclarative, s.worlds.DefaultWorld())
	if err != nil {
		slog.Error("appbuild: ACL gate unavailable; gated graph queries REFUSED", "err", err)
		return refusingGraphQuery{err: err}
	}
	var redactor visibility.FieldRedactor = visibility.NopRedactor{}
	if s.fieldReads != nil {
		redactor = s.fieldReads
	}
	reader, err := visibility.NewPolicyReader(gate, redactor, s.store, familiesOption(s.worlds))
	if err != nil {
		slog.Error("appbuild: policy reader unavailable; gated graph queries REFUSED", "err", err)
		return refusingGraphQuery{err: err}
	}
	return filteredGraphQuery{raw: s.store, filter: reader}
}

// entityFilter is the part of [visibility.Reader] the gated queryer uses.
type entityFilter interface {
	Filter(ctx context.Context, candidates []*entity.Entity) []*entity.Entity
}

// filteredGraphQuery runs queries on raw and keeps what filter keeps.
type filteredGraphQuery struct {
	raw    store.GraphQueryer
	filter entityFilter
}

// GraphQuery yields the readable rows of q, at most q.Limit of them.
func (g filteredGraphQuery) GraphQuery(ctx context.Context, q store.GraphQuery) iter.Seq2[*entity.Entity, error] {
	limit := q.Limit
	q.Limit, q.Offset = 0, 0
	return func(yield func(*entity.Entity, error) bool) {
		sent := 0
		page := make([]*entity.Entity, 0, gatedGraphPage)
		flush := func() bool {
			for _, e := range g.filter.Filter(ctx, page) {
				if limit > 0 && sent >= limit {
					return false
				}
				sent++
				if !yield(e, nil) {
					return false
				}
			}
			page = page[:0]
			return true
		}
		for e, err := range g.raw.GraphQuery(ctx, q) {
			if err != nil {
				yield(nil, err)
				return
			}
			page = append(page, e)
			if len(page) == gatedGraphPage && !flush() {
				return
			}
		}
		flush()
	}
}

// GraphCount counts the readable rows of q. total is the readable rows of
// the type, which the gated queryer does not count, so it equals matched.
func (g filteredGraphQuery) GraphCount(ctx context.Context, q store.GraphQuery) (matched, total int, err error) {
	q.Limit, q.Offset = 0, 0
	for _, err := range g.GraphQuery(ctx, q) {
		if err != nil {
			return 0, 0, err
		}
		matched++
	}
	return matched, matched, nil
}

// MatchingFaces is refused; see [errGatedMatchingFaces].
func (filteredGraphQuery) MatchingFaces(
	context.Context, store.GraphQuery, []string,
) (map[string][]entity.Face, error) {
	return nil, errGatedMatchingFaces
}

// MatchingFacesBatch is refused; see [errGatedMatchingFaces].
func (filteredGraphQuery) MatchingFacesBatch(
	context.Context, []store.FaceProbe,
) ([]map[string][]entity.Face, error) {
	return nil, errGatedMatchingFaces
}

// refusingGraphQuery fails every query with err.
type refusingGraphQuery struct{ err error }

// GraphQuery yields err.
func (r refusingGraphQuery) GraphQuery(context.Context, store.GraphQuery) iter.Seq2[*entity.Entity, error] {
	return func(yield func(*entity.Entity, error) bool) { yield(nil, r.err) }
}

// GraphCount returns err.
func (r refusingGraphQuery) GraphCount(context.Context, store.GraphQuery) (matched, total int, err error) {
	return 0, 0, r.err
}

// MatchingFaces returns err.
func (r refusingGraphQuery) MatchingFaces(
	context.Context, store.GraphQuery, []string,
) (map[string][]entity.Face, error) {
	return nil, r.err
}

// MatchingFacesBatch returns err.
func (r refusingGraphQuery) MatchingFacesBatch(
	context.Context, []store.FaceProbe,
) ([]map[string][]entity.Face, error) {
	return nil, r.err
}
