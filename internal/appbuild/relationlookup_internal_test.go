package appbuild

import (
	"context"
	"errors"
	"iter"
	"maps"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// failingRelations is a store whose relation listing fails.
type failingRelations struct {
	store.Store
	err error
}

func (f failingRelations) ListRelations(context.Context, store.RelationQuery) iter.Seq2[*entity.Relation, error] {
	return func(yield func(*entity.Relation, error) bool) { yield(nil, f.err) }
}

// countsLookup is the read both appbuild adapters share.
type countsLookup interface {
	OutgoingCounts(ctx context.Context, from entity.Ref) (map[string]int, error)
}

func facedEdgeStore(t *testing.T) store.Store {
	t.Helper()
	st := memstore.New()
	for _, k := range []entity.RelationKey{
		{From: "D-1", Type: "owner", To: "P-1"},
		{From: "D-1", FromFace: "draft", Type: "reviewed-by", To: "P-2"},
		{From: "D-1", FromFace: "published", Type: "approved-by", To: "P-3"},
	} {
		if _, err := st.CreateRelation(context.Background(), k, nil); err != nil {
			t.Fatalf("create %s: %v", k, err)
		}
	}
	return st
}

func TestOutgoingCountsPerFace(t *testing.T) {
	st := facedEdgeStore(t)
	lookups := map[string]countsLookup{
		"relation lookup":  storeRelationLookup{st: st},
		"transition graph": transitionGraph{st: st},
	}
	for name, lookup := range lookups {
		for _, tc := range []struct {
			ref  entity.Ref
			want map[string]int
		}{
			{entity.Ref{ID: "D-1", Face: "draft"}, map[string]int{"owner": 1, "reviewed-by": 1}},
			{entity.Ref{ID: "D-1", Face: "published"}, map[string]int{"owner": 1, "approved-by": 1}},
			{entity.Ref{ID: "D-1"}, map[string]int{"owner": 1}},
		} {
			t.Run(name+"/"+tc.ref.String(), func(t *testing.T) {
				got, err := lookup.OutgoingCounts(context.Background(), tc.ref)
				if err != nil {
					t.Fatal(err)
				}
				if !maps.Equal(got, tc.want) {
					t.Fatalf("counts = %v, want %v", got, tc.want)
				}
			})
		}
	}
}

func TestOutgoingCountsStoreError(t *testing.T) {
	boom := errors.New("boom")
	st := failingRelations{Store: memstore.New(), err: boom}
	lookups := map[string]countsLookup{
		"relation lookup":  storeRelationLookup{st: st},
		"transition graph": transitionGraph{st: st},
	}
	for name, lookup := range lookups {
		t.Run(name, func(t *testing.T) {
			if _, err := lookup.OutgoingCounts(context.Background(), entity.Ref{ID: "D-1", Face: "draft"}); !errors.Is(err, boom) {
				t.Fatalf("err = %v, want boom", err)
			}
		})
	}
	t.Run("batch", func(t *testing.T) {
		_, err := storeRelationLookup{st: st}.OutgoingCountsBatch(context.Background(), []entity.Ref{{ID: "D-1"}})
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want boom", err)
		}
	})
}
