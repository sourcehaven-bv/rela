package proposalstest

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

func keepLive(property string) proposals.Resolution {
	return proposals.Resolution{Property: property, Choice: proposals.ChoiceKeepLive, Version: "raw-1", By: "alice"}
}

// resolve records r on op seq at the changeset's current revision.
func resolve(
	t *testing.T, s proposals.Store, id string, seq int, r proposals.Resolution,
) (proposals.Changeset, error) {
	t.Helper()
	have, err := s.Get(context.Background(), id, T0)
	require.NoError(t, err)
	return s.ResolveOp(context.Background(), id, seq, have.Revision, r, T0)
}

func withBody(op proposals.Op) proposals.Op {
	op.Body = &proposals.Text{Base: "old body", Proposed: "new body"}
	return op
}

func testResolveRecords(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	cs := withOps(t, s, 1, withBody(PatchOp("T-1")))
	got, err := resolve(t, s, cs.ID, 1, keepLive("title"))
	require.NoError(t, err)
	assert.Greater(t, got.Revision, cs.Revision)
	want := keepLive("title")
	want.At = T0
	assert.Equal(t, []proposals.Resolution{want}, got.Ops[0].Resolved)

	take := proposals.Resolution{Choice: proposals.ChoiceTakeProposed, Version: "raw-2", By: "bob"}
	_, err = resolve(t, s, cs.ID, 1, take)
	require.NoError(t, err)
	again := keepLive("title")
	again.By = "carol"
	got, err = resolve(t, s, cs.ID, 1, again)
	require.NoError(t, err)
	require.Len(t, got.Ops[0].Resolved, 2, "a second resolution of one conflict replaces the first")
	assert.Equal(t, "bob", got.Ops[0].Resolved[0].By)
	assert.Equal(t, "carol", got.Ops[0].Resolved[1].By)

	read, err := s.Get(context.Background(), cs.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, got.Ops[0].Resolved, read.Ops[0].Resolved, "the resolutions are stored")
}

func testResolveRefuses(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	open := openWithOps(t, s, 1, PatchOp("T-1"))
	_, err := s.ResolveOp(ctx, open.ID, 1, open.Revision, keepLive("title"), T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "an open changeset is not reviewed yet")

	cs := withOps(t, s, 2, PatchOp("T-1"), CreateOp("T-9"), PatchOp("T-2"))
	_, err = s.ResolveOp(ctx, cs.ID, 1, cs.Revision-1, keepLive("title"), T0)
	require.ErrorIs(t, err, proposals.ErrChanged)
	_, err = resolve(t, s, cs.ID, 2, keepLive("title"))
	require.ErrorIs(t, err, proposals.ErrConflict, "only a patch is resolved")
	_, err = resolve(t, s, cs.ID, 1, keepLive("owner"))
	require.ErrorIs(t, err, proposals.ErrInvalid, "a property the op does not name")
	_, err = resolve(t, s, cs.ID, 1, keepLive(""))
	require.ErrorIs(t, err, proposals.ErrInvalid, "the op proposes no body")
	hunk := proposals.Resolution{Hunk: 1, Choice: proposals.ChoiceTakeProposed, Version: "raw-1", By: "alice"}
	_, err = resolve(t, s, cs.ID, 1, hunk)
	require.ErrorIs(t, err, proposals.ErrInvalid, "one hunk is not taken")
	noVersion := keepLive("title")
	noVersion.Version = ""
	_, err = resolve(t, s, cs.ID, 1, noVersion)
	require.ErrorIs(t, err, proposals.ErrInvalid)
	noReviewer := keepLive("title")
	noReviewer.By = ""
	_, err = resolve(t, s, cs.ID, 1, noReviewer)
	require.ErrorIs(t, err, proposals.ErrInvalid)

	_, err = s.RejectOps(ctx, cs.ID, []int{3}, "alice", T0.Add(day), T0)
	require.NoError(t, err)
	_, err = resolve(t, s, cs.ID, 3, keepLive("title"))
	require.ErrorIs(t, err, proposals.ErrConflict, "a decided op")
	_, err = s.ClaimOps(ctx, cs.ID, claim(1), T0)
	require.NoError(t, err)
	have, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	_, err = s.ResolveOp(ctx, cs.ID, 1, have.Revision, keepLive("title"), T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "an op being applied")
}

func testResolvedClearedByEdit(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	op := withBody(PatchOp("T-1"))
	op.Values = append(op.Values, proposals.Value{
		Property: "lane", Base: json.RawMessage(`"a"`), Proposed: json.RawMessage(`"b"`),
	})
	cs := withOps(t, s, 1, op)
	for _, r := range []proposals.Resolution{keepLive("title"), keepLive("lane"), keepLive("")} {
		_, err := resolve(t, s, cs.ID, 1, r)
		require.NoError(t, err)
	}
	got, err := s.EditOp(ctx, cs.ID, 1, []proposals.Value{{Property: "title", Proposed: json.RawMessage(`"x"`)}},
		nil, "bob", T0)
	require.NoError(t, err)
	assert.Equal(t, []string{"lane", ""}, resolvedProperties(got.Ops[0]), "an edit of title drops its resolution")
	body := "edited"
	got, err = s.EditOp(ctx, cs.ID, 1, nil, &body, "bob", T0)
	require.NoError(t, err)
	assert.Equal(t, []string{"lane"}, resolvedProperties(got.Ops[0]), "an edit of the body drops its resolutions")
}

func testResolvedClearedByErase(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"))
	_, err := resolve(t, s, cs.ID, 1, keepLive("title"))
	require.NoError(t, err)
	_, err = s.EraseEntity(ctx, faceless("T-1"), T0)
	require.NoError(t, err)
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Empty(t, got.Ops[0].Resolved)
}

func resolvedProperties(op proposals.Op) []string {
	out := make([]string, 0, len(op.Resolved))
	for _, r := range op.Resolved {
		out = append(out, r.Property)
	}
	return out
}
