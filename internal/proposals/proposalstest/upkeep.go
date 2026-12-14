package proposalstest

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// erase erases ref from s, and checks that the count before and the result agree.
func erase(ctx context.Context, t *testing.T, s proposals.Store, ref entity.Ref, now time.Time) int {
	t.Helper()
	want, err := s.CountErasable(ctx, ref, now)
	require.NoError(t, err)
	got, err := s.EraseEntity(ctx, ref, now)
	require.NoError(t, err)
	require.Equal(t, want, got, "the count of %s before the erasure", ref)
	left, err := s.CountErasable(ctx, ref, now)
	require.NoError(t, err)
	require.Zero(t, left, "changesets that still hold %s", ref)
	return got
}

func purge(ctx context.Context, t *testing.T, s proposals.Store, userKey string, want int) {
	t.Helper()
	n, err := s.PurgeProposer(ctx, userKey)
	require.NoError(t, err)
	require.Equal(t, want, n)
}

// onFace returns a patch of one content state of [gone].
func onFace(face entity.Face) proposals.Op {
	op := PatchOp(gone)
	op.Target.Face = face
	return op
}

// fromFace returns a relate from one content state of [gone] to to.
func fromFace(face entity.Face, to string) proposals.Op {
	op := RelateOp(gone, to)
	op.Relation.From.Face = face
	return op
}

func opsOf(ctx context.Context, t *testing.T, s proposals.Store, id string) []proposals.Op {
	t.Helper()
	cs, err := s.Get(ctx, id, T0)
	require.NoError(t, err)
	return cs.Ops
}

func erasedSeqs(ctx context.Context, t *testing.T, s proposals.Store, id string) []int {
	t.Helper()
	out := []int{}
	for _, op := range opsOf(ctx, t, s, id) {
		if op.Erased {
			out = append(out, op.Seq)
		}
	}
	return out
}

// testEraseOneState pins that the erasure of one content state takes the ops on
// it and the relations from it. A relation to the entity stays, and so does a
// proposed state with that name, which is looked up as the entity.
func testEraseOneState(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	draft, live := mustFace(t, "draft"), mustFace(t, "live")
	added := onFace(live)
	added.Kind, added.AddsFace = proposals.OpCreate, true
	onAdded := onFace(live)
	onAdded.Origin = 1
	cs := withOps(t, s, 1, added, onAdded, onFace(draft), fromFace(draft, "T-2"), fromFace(live, "T-2"),
		RelateOp("T-2", gone), PatchOp(gone), fromFace(entity.ImplicitFace, "T-2"))
	onlyLive := withOps(t, s, 2, onFace(live))

	assert.Equal(t, 1, erase(ctx, t, s, entity.Ref{ID: gone, Face: draft}, T0))
	assert.Equal(t, []int{3, 4}, erasedSeqs(ctx, t, s, cs.ID))
	assert.Equal(t, 2, erase(ctx, t, s, entity.Ref{ID: gone, Face: live}, T0))
	assert.Equal(t, []int{3, 4, 5}, erasedSeqs(ctx, t, s, cs.ID), "a proposed state stays while the entity is there")
	assert.Equal(t, []int{1}, erasedSeqs(ctx, t, s, onlyLive.ID))
	assert.Equal(t, 1, erase(ctx, t, s, faceless(gone), T0))
	assert.Equal(t, []int{1, 2, 3, 4, 5, 6, 7, 8}, erasedSeqs(ctx, t, s, cs.ID))
}

// testMoveFace pins that a move takes along what an erasure of the old state
// would reach, and nothing else.
func testMoveFace(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	draft, live := mustFace(t, "draft"), mustFace(t, "live")
	added := onFace(draft)
	added.Kind, added.AddsFace = proposals.OpCreate, true
	cs := withOps(t, s, 1, onFace(draft), fromFace(draft, gone), PatchOp(gone), RelateOp("T-2", gone))
	untouched := withOps(t, s, 2, added)

	require.NoError(t, s.MoveFace(ctx, gone, draft, live, T0.Add(time.Minute)))
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Greater(t, got.Revision, cs.Revision)
	want := slices.Clone(cs.Ops)
	want[0].Target.Face = live
	rel := *want[1].Relation
	rel.From.Face = live
	want[1].Relation = &rel
	assert.Equal(t, want, got.Ops)
	same, err := s.Get(ctx, untouched.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, untouched, same)

	assert.Zero(t, erase(ctx, t, s, entity.Ref{ID: gone, Face: draft}, T0))
	assert.Equal(t, 1, erase(ctx, t, s, entity.Ref{ID: gone, Face: live}, T0))
}

// testMoveImplicitFace pins the move of a type that gets faces. The store does
// not know whether a relation starts at the entity, so it leaves that one.
func testMoveImplicitFace(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	draft := mustFace(t, "draft")
	cs := withOps(t, s, 1, PatchOp(gone), RelateOp(gone, "T-2"))
	require.NoError(t, s.MoveFace(ctx, gone, entity.ImplicitFace, draft, T0))
	ops := opsOf(ctx, t, s, cs.ID)
	assert.Equal(t, entity.Ref{ID: gone, Face: draft}, ops[0].Target)
	assert.Equal(t, faceless(gone), ops[1].Relation.From)
}

// testEraseRelation pins that only the ops on that relation lose their content,
// that the ids stay, and that a later delete of an end still takes its id.
func testEraseRelation(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	draft := mustFace(t, "draft")
	text := json.RawMessage(`"` + secret + `"`)
	full := func(op proposals.Op) proposals.Op {
		op.Relation.Values = []proposals.Value{{Property: "why", Proposed: text}}
		op.Body, op.Warnings = &proposals.Text{Proposed: secret}, []string{secret}
		return op
	}
	otherType := RelateOp(gone, "T-2")
	otherType.Relation.Type = "other"
	own := full(RelateOp("N-1", "T-2"))
	own.Relation.FromOrigin = 6
	cs := withOps(t, s, 1, full(RelateOp(gone, "T-2")), otherType, RelateOp(gone, "T-3"), fromFace(draft, "T-2"),
		PatchOp(gone), ChosenIDOp("N-1"), own)
	key := entity.RelationKey{
		From: gone, FromFace: entity.ImplicitFace, Type: cs.Ops[0].Relation.Type, To: "T-2",
	}

	n, err := s.EraseRelation(ctx, key, T0)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, []int{1}, erasedSeqs(ctx, t, s, cs.ID))
	got := opsOf(ctx, t, s, cs.ID)[0]
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), secret)
	assert.Equal(t, gone, got.Relation.From.ID)
	assert.Equal(t, "T-2", got.Relation.To)

	n, err = s.EraseRelation(ctx, key, T0)
	require.NoError(t, err)
	assert.Zero(t, n, "a repeat finds nothing")
	key.From = "N-1"
	n, err = s.EraseRelation(ctx, key, T0)
	require.NoError(t, err)
	assert.Zero(t, n, "a relation from a proposed entity is not a stored one")
	erase(ctx, t, s, faceless(gone), T0)
	assert.NotContains(t, rawOf(t, s, cs.ID, T0), gone)
}

// testStoredRefs pins the list that the sweep reads: each row once, in order, in
// pages, from expired changesets too, without creates and without erased ids.
func testStoredRefs(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	draft, live := mustFace(t, "draft"), mustFace(t, "live")
	added := onFace(live)
	added.Kind, added.AddsFace = proposals.OpCreate, true
	onCreate := PatchOp("N-1")
	onCreate.Origin = 1
	withOps(t, s, 1, ChosenIDOp("N-1"), onCreate, PatchOp("T-2"), PatchOp("T-2"), added, onFace(draft))
	withOps(t, s, 2, RelateOp("T-2", "a-1"), PatchOp("N-1"), PatchOp("E-1"))
	short := NewChangeset(agent, 3)
	short.Expires = T0.Add(time.Minute)
	short = create(t, s, short)
	_, err := add(ctx, s, short.ID, agent, short.Source, []proposals.Op{PatchOp("OLD-1")}, T0)
	require.NoError(t, err)
	erase(ctx, t, s, faceless("E-1"), T0)

	want := []entity.Ref{
		faceless(gone), {ID: gone, Face: draft}, faceless("N-1"), faceless("OLD-1"), faceless("T-2"), faceless("a-1"),
	}
	for _, size := range []int{1, 2, len(want), 0} {
		var got []entity.Ref
		var after entity.Ref
		for {
			page, err := s.StoredRefs(ctx, after, size)
			require.NoError(t, err)
			got = append(got, page...)
			if len(page) < proposals.ClampLimit(size) {
				break
			}
			after = page[len(page)-1]
		}
		assert.Equal(t, want, got, "pages of %d", size)
	}
}
