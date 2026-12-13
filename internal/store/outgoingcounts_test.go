package store_test

import (
	"context"
	"errors"
	"iter"
	"maps"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// relationLister yields every relation whose source is in the query's
// EntityIDs, then err if set, and records each query.
type relationLister struct {
	rels    []*entity.Relation
	err     error
	queries []store.RelationQuery
}

func (l *relationLister) ListRelations(_ context.Context, q store.RelationQuery) iter.Seq2[*entity.Relation, error] {
	l.queries = append(l.queries, q)
	return func(yield func(*entity.Relation, error) bool) {
		for _, r := range l.rels {
			if (r == nil || slices.Contains(q.EntityIDs, r.From)) && !yield(r, nil) {
				return
			}
		}
		if l.err != nil {
			yield(nil, l.err)
		}
	}
}

func facedEdges() []*entity.Relation {
	return []*entity.Relation{
		{From: "D-1", Type: "owner", To: "P-1"},
		{From: "D-1", FromFace: "draft", Type: "reviewed-by", To: "P-2"},
		{From: "D-1", FromFace: "draft", Type: "reviewed-by", To: "P-3"},
		{From: "D-1", FromFace: "published", Type: "approved-by", To: "P-4"},
		{From: "D-2", Type: "owner", To: "P-1"},
	}
}

func TestOutgoingCounts(t *testing.T) {
	draft := entity.Ref{ID: "D-1", Face: "draft"}
	published := entity.Ref{ID: "D-1", Face: "published"}
	zero := entity.Ref{ID: "D-1"}
	for _, tc := range []struct {
		name string
		refs []entity.Ref
		want map[entity.Ref]map[string]int
	}{
		{"draft counts identity and draft edges", []entity.Ref{draft},
			map[entity.Ref]map[string]int{draft: {"owner": 1, "reviewed-by": 2}}},
		{"published counts identity and published edges", []entity.Ref{published},
			map[entity.Ref]map[string]int{published: {"owner": 1, "approved-by": 1}}},
		{"zero face counts identity edges only", []entity.Ref{zero},
			map[entity.Ref]map[string]int{zero: {"owner": 1}}},
		{"faces of one id and a repeat", []entity.Ref{draft, published, draft, {ID: "D-9"}},
			map[entity.Ref]map[string]int{
				draft:       {"owner": 1, "reviewed-by": 2},
				published:   {"owner": 1, "approved-by": 1},
				{ID: "D-9"}: {},
			}},
		{"no refs", nil, map[entity.Ref]map[string]int{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := &relationLister{rels: facedEdges()}
			got, err := store.OutgoingCounts(context.Background(), l, tc.refs)
			if err != nil {
				t.Fatal(err)
			}
			if !maps.EqualFunc(got, tc.want, maps.Equal) {
				t.Fatalf("counts = %v, want %v", got, tc.want)
			}
			if len(tc.refs) > 0 && len(l.queries) != 1 {
				t.Fatalf("queries = %d, want 1", len(l.queries))
			}
			for _, q := range l.queries {
				if q.FromFace != nil || q.Direction != store.DirectionOutgoing || !slices.IsSorted(q.EntityIDs) {
					t.Fatalf("query = %+v, want outgoing, every tail, sorted ids", q)
				}
			}
		})
	}
}

func TestOutgoingCounts_StoreErrorReturned(t *testing.T) {
	boom := errors.New("boom")
	draft := entity.Ref{ID: "D-1", Face: "draft"}
	t.Run("batch", func(t *testing.T) {
		l := &relationLister{rels: facedEdges(), err: boom}
		got, err := store.OutgoingCounts(context.Background(), l, []entity.Ref{draft, {ID: "D-2"}})
		if !errors.Is(err, boom) || got != nil {
			t.Fatalf("got %v, %v; want nil, boom", got, err)
		}
	})
	t.Run("one row", func(t *testing.T) {
		l := &relationLister{rels: facedEdges(), err: boom}
		got, err := store.OutgoingCountsOf(context.Background(), l, draft)
		if !errors.Is(err, boom) || got != nil {
			t.Fatalf("got %v, %v; want nil, boom", got, err)
		}
	})
}

func TestOutgoingCounts_NilRelationSkipped(t *testing.T) {
	ref := entity.Ref{ID: "D-1", Face: "draft"}
	l := &relationLister{rels: []*entity.Relation{nil, {From: "D-1", Type: "owner", To: "P-1"}}}
	got, err := store.OutgoingCountsOf(context.Background(), l, ref)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, map[string]int{"owner": 1}) {
		t.Fatalf("counts = %v, want owner 1", got)
	}
}

func TestRefOwnsEdge(t *testing.T) {
	for _, tc := range []struct {
		name string
		ref  entity.Ref
		rel  *entity.Relation
		want bool
	}{
		{"identity edge on a face", entity.Ref{ID: "A", Face: "draft"}, &entity.Relation{From: "A"}, true},
		{"own face edge", entity.Ref{ID: "A", Face: "draft"}, &entity.Relation{From: "A", FromFace: "draft"}, true},
		{"other face edge", entity.Ref{ID: "A", Face: "draft"}, &entity.Relation{From: "A", FromFace: "live"}, false},
		{"face edge on the zero face", entity.Ref{ID: "A"}, &entity.Relation{From: "A", FromFace: "draft"}, false},
		{"other source", entity.Ref{ID: "A"}, &entity.Relation{From: "B"}, false},
		{"nil edge", entity.Ref{ID: "A"}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.ref.OwnsEdge(tc.rel); got != tc.want {
				t.Fatalf("OwnsEdge = %v, want %v", got, tc.want)
			}
		})
	}
}
