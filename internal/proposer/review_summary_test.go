package proposer

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

func TestReviewSummaryRequiresCandidateFace(t *testing.T) {
	family := entity.Ref{ID: "A"}
	candidate := entity.Ref{ID: "A", Face: "private"}
	other := entity.Ref{ID: "B"}
	ops := []proposals.Op{
		{Seq: 1, Kind: proposals.OpCreate, Target: candidate, AddsFace: true},
		{Seq: 2, Kind: proposals.OpPatch, Target: candidate, Origin: 1},
		{Seq: 3, Kind: proposals.OpRelate, Relation: &proposals.Relation{From: candidate, FromOrigin: 1, To: "B"}},
		{Seq: 4, Kind: proposals.OpRelate, Relation: &proposals.Relation{From: other, To: "A", ToOrigin: 1}},
	}
	ends := proposals.Ends(ops)
	seen := map[entity.Ref]bool{family: true, other: true}
	for i, op := range ops {
		require.False(t, reviewable(op, ends[i], seen, map[int]bool{1: false}), "op %d", i)
		require.True(t, reviewable(op, ends[i], seen, map[int]bool{1: true}), "op %d", i)
	}
}
