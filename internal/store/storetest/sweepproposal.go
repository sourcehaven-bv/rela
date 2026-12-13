package storetest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// RunSweepProposalTests pins that a version names who proposed its write
// ([store.Proposal]), for entities and relations, and that a direct write
// clears it. The sweep reads it from the live row, so every write path of a
// backend has to store it.
//
// sweepNow must run one tick that treats every row as settled.
func RunSweepProposalTests(t *testing.T, f Factory, sweepNow func(t *testing.T, s store.Store)) {
	proposal := store.Proposal{Changeset: "CS-1", User: "bot \"x\"\x00é", Tool: "mcp"}
	proposed := func() context.Context {
		return store.WithProposal(
			store.WithAttribution(ctx(), store.Attribution{User: "edith", Tool: "data-entry"}), proposal)
	}
	copied := store.Origin{Kind: store.OriginCopy, Source: "POL-9", SourceType: "policy", Definition: "publish"}
	policy := func(id, body string) *entity.Entity {
		e := entity.New(id, "policy")
		e.Content = body
		return e
	}
	versions := func(t *testing.T, s store.Store, id string) []store.VersionMeta {
		t.Helper()
		metas, err := versionsOf(t, s).ListVersions(ctx(), entity.Ref{ID: id})
		require.NoError(t, err)
		return metas
	}

	t.Run("CreateThenDirectEdit", func(t *testing.T) {
		s := f(t)
		require.NoError(t, s.CreateEntity(store.WithOrigin(proposed(), copied), policy("POL-1", "proposed")))
		sweepNow(t, s)
		require.NoError(t, s.UpdateEntity(ctx(), policy("POL-1", "direct")))
		sweepNow(t, s)

		metas := versions(t, s, "POL-1")
		require.Len(t, metas, 2)
		require.Equal(t, proposal, metas[0].Proposal)
		require.Equal(t, copied, metas[0].Origin, "a copy under a proposal keeps its own origin")
		require.Equal(t, "edith", metas[0].PrincipalUser, "the reviewer is the author")
		require.True(t, metas[1].Proposal.IsZero(), "a direct edit has no proposer")

		snap, err := versionsOf(t, s).GetVersion(ctx(), entity.Ref{ID: "POL-1"}, 1)
		require.NoError(t, err)
		require.Equal(t, proposal, snap.Proposal)
	})

	t.Run("Update", func(t *testing.T) {
		s := f(t)
		require.NoError(t, s.CreateEntity(ctx(), policy("POL-2", "direct")))
		sweepNow(t, s)
		require.NoError(t, s.UpdateEntity(proposed(), policy("POL-2", "proposed")))
		sweepNow(t, s)

		metas := versions(t, s, "POL-2")
		require.Len(t, metas, 2)
		require.True(t, metas[0].Proposal.IsZero())
		require.Equal(t, proposal, metas[1].Proposal)
	})

	t.Run("SynchronousCapture", func(t *testing.T) {
		s := f(t)
		require.NoError(t, versionsOf(t, s).WriteVersion(ctx(), store.VersionInput{
			EntityID: "POL-3", Op: store.VersionOpDelete, Type: "policy", Content: "last",
			SchemaHash: "schema-proposal", Projection: []byte(`{"entities":{},"types":{}}`), Proposal: proposal,
		}))
		require.NoError(t, versionsOf(t, s).WriteVersion(ctx(), store.VersionInput{
			EntityID: "POL-12", Op: store.VersionOpRename, PrevID: "POL-13", Type: "policy", Content: "same",
			SchemaHash: "schema-proposal", Projection: []byte(`{"entities":{},"types":{}}`), Proposal: proposal,
		}))
		for _, id := range []string{"POL-3", "POL-12"} {
			metas := versions(t, s, id)
			require.Len(t, metas, 1, id)
			require.Equal(t, proposal, metas[0].Proposal, id)
		}
	})

	t.Run("Relation", func(t *testing.T) {
		s := f(t)
		for _, id := range []string{"POL-4", "POL-5"} {
			require.NoError(t, s.CreateEntity(ctx(), policy(id, "body")))
		}
		key := entity.RelationKey{From: "POL-4", Type: "relates-to", To: "POL-5"}
		write := func(ctx context.Context, content string, create bool) {
			t.Helper()
			data := store.RelationData{Content: content}
			var err error
			if create {
				_, err = s.CreateRelation(ctx, key, &data)
			} else {
				_, err = s.UpdateRelation(ctx, key, data)
			}
			require.NoError(t, err)
			sweepNow(t, s)
		}
		write(proposed(), "v1", true)
		write(ctx(), "v2", false)
		write(proposed(), "v3", false)

		v, q := versionsOf(t, s), store.RelationHistoryQuery{Key: key}
		metas, err := v.ListRelationVersions(ctx(), q)
		require.NoError(t, err)
		require.Len(t, metas, 3)
		require.Equal(t, proposal, metas[0].Proposal)
		require.True(t, metas[1].Proposal.IsZero())
		require.Equal(t, proposal, metas[2].Proposal)
		snap, err := v.GetRelationVersion(ctx(), q, 3)
		require.NoError(t, err)
		require.Equal(t, proposal, snap.Proposal)
	})

	t.Run("SoftDeleteAndRestoreKeepIt", func(t *testing.T) {
		s := f(t)
		sd, ok := s.(store.SoftDeleteProvider)
		if !ok {
			t.Skip("no soft delete")
		}
		require.NoError(t, s.CreateEntity(proposed(), policy("POL-6", "a")))
		require.NoError(t, s.CreateEntity(ctx(), policy("POL-7", "b")))
		key := entity.RelationKey{From: "POL-6", Type: "relates-to", To: "POL-7"}
		_, err := s.CreateRelation(proposed(), key, &store.RelationData{})
		require.NoError(t, err)
		_, err = sd.SoftDelete().MarkDeleted(ctx(), "POL-6", "edith")
		require.NoError(t, err)
		_, err = sd.SoftDelete().Unmark(ctx(), "POL-6")
		require.NoError(t, err)
		sweepNow(t, s)

		metas := versions(t, s, "POL-6")
		require.Len(t, metas, 1)
		require.Equal(t, proposal, metas[0].Proposal)
		rel, err := versionsOf(t, s).ListRelationVersions(ctx(), store.RelationHistoryQuery{Key: key})
		require.NoError(t, err)
		require.Len(t, rel, 1)
		require.Equal(t, proposal, rel[0].Proposal)
	})

	t.Run("FamilyReplacement", func(t *testing.T) {
		s := f(t)
		require.NoError(t, s.CreateEntity(proposed(), policy("POL-8", "proposed")))
		sweepNow(t, s)
		require.NoError(t, familyReplacerOf(t, s).ReplaceEntityFamily(ctx(), "POL-8",
			[]store.FamilyReplacement{{Entity: policy("POL-8", "converted")}}))
		sweepNow(t, s)
		metas := versions(t, s, "POL-8")
		require.Len(t, metas, 2)
		require.True(t, metas[1].Proposal.IsZero(), "a direct conversion has no proposer")

		require.NoError(t, familyReplacerOf(t, s).ReplaceEntityFamily(proposed(), "POL-8",
			[]store.FamilyReplacement{{Entity: policy("POL-8", "converted again")}}))
		sweepNow(t, s)
		metas = versions(t, s, "POL-8")
		require.Len(t, metas, 3)
		require.Equal(t, proposal, metas[2].Proposal)
	})

	t.Run("SwapRelationEndpoints", func(t *testing.T) {
		s := f(t)
		for _, id := range []string{"POL-10", "POL-11"} {
			require.NoError(t, s.CreateEntity(ctx(), policy(id, "body")))
		}
		_, err := s.CreateRelation(proposed(),
			entity.RelationKey{From: "POL-10", Type: "relates-to", To: "POL-11"}, &store.RelationData{})
		require.NoError(t, err)
		_, err = store.SwapRelationEndpoints(ctx(), s, "relates-to")
		require.NoError(t, err)
		sweepNow(t, s)
		metas, err := versionsOf(t, s).ListRelationVersions(ctx(), store.RelationHistoryQuery{
			Key: entity.RelationKey{From: "POL-11", Type: "relates-to", To: "POL-10"},
		})
		require.NoError(t, err)
		require.NotEmpty(t, metas)
		require.True(t, metas[len(metas)-1].Proposal.IsZero(), "a direct swap clears the proposer")
	})
}
