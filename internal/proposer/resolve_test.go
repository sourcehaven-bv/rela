package proposer_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

var _ proposer.ResolutionChecker = (*entitymanager.Changesets)(nil)

// reviewStores are the proposal stores the review tests run on. A postgres
// build adds its own.
var reviewStores = map[string]func(t *testing.T) proposals.Store{"kv": newKVProposals}

// bob returns a live ctx of bob, bound to the fixture's policy.
func (f *fixture) bob(t *testing.T) context.Context {
	t.Helper()
	ctx := principal.With(context.Background(), principal.Principal{User: "bob", Tool: principal.ToolMCP})
	return acltest.Bind(ctx, t, f.acl)
}

// conflicted proposes a new title for T-1 as alice, submits it, and then
// changes the title live, so the op conflicts.
func (f *fixture) conflicted(t *testing.T) proposals.Changeset {
	t.Helper()
	ctx, s, _ := f.open(t)
	_, err := f.w.PatchEntity(ctx, "T-1", setTitle("proposed"))
	require.NoError(t, err)
	_, err = f.w.Submit(ctx, source, s.Changeset())
	require.NoError(t, err)
	_, err = f.mgr.PatchEntity(f.live(t), "T-1", setTitle("moved"))
	require.NoError(t, err)
	return f.stored(t, s.Changeset())
}

// selection is cs as Apply takes it, with its first op selected.
func selection(t *testing.T, cs proposals.Changeset) []entitymanager.ApplyOp {
	t.Helper()
	ops, err := proposer.ApplyOpsOf(cs, []int{cs.Ops[0].Seq})
	require.NoError(t, err)
	return ops
}

func (f *fixture) newReviewer(t *testing.T) (*proposer.Reviewer, *entitymanager.Changesets) {
	t.Helper()
	checker, err := entitymanager.NewChangesets(f.mgr)
	require.NoError(t, err)
	r, err := proposer.NewReviewer(proposer.ReviewDeps{Checker: checker, Store: f.props, Clock: f.clock})
	require.NoError(t, err)
	return r, checker
}

func TestNewReviewer_RejectsMissing(t *testing.T) {
	_, err := proposer.NewReviewer(proposer.ReviewDeps{})
	require.Error(t, err)
}

// TestResolve_EndToEnd pins that bob resolves a conflict, alice applies it,
// and the raw version never leaves the server.
func TestResolve_EndToEnd(t *testing.T) {
	for name, open := range reviewStores {
		t.Run(name, func(t *testing.T) {
			f := newFixtureWith(t, open(t))
			cs := f.conflicted(t)
			r, checker := f.newReviewer(t)
			bob := f.bob(t)
			checks, err := checker.Check(bob, selection(t, cs))
			require.NoError(t, err)
			require.Equal(t, entitymanager.CheckConflict, checks[0].Outcome)
			validator := checks[0].Rows[0].Version

			ask := proposer.ResolveRequest{
				Changeset: cs.ID, Revision: cs.Revision, Seq: 1, Property: "title",
				Choice: proposals.ChoiceTakeProposed, Validator: validator,
			}
			require.NoError(t, r.Resolve(bob, ask))
			stored, err := f.st.GetEntity(context.Background(), entity.Ref{ID: "T-1"})
			require.NoError(t, err)
			raw := string(store.VersionOf(stored))
			resolved := f.stored(t, cs.ID).Ops[0].Resolved
			require.Len(t, resolved, 1)
			assert.Equal(t, "bob", resolved[0].By)
			assert.Equal(t, raw, resolved[0].Version)
			assert.NotEqual(t, raw, validator)

			res, err := checker.Apply(f.live(t), entitymanager.ApplyRequest{
				Proposer: audit.Proposal{Changeset: cs.ID, User: "alice", Tool: "mcp"},
				Ops:      selection(t, f.stored(t, cs.ID)),
				Record:   func(context.Context, store.Store, []entitymanager.ApplyOutcome) error { return nil },
			})
			require.NoError(t, err)
			assert.Equal(t, entitymanager.OutcomeApplied, res.Outcomes[0].Outcome)
			got, err := f.st.GetEntity(context.Background(), entity.Ref{ID: "T-1"})
			require.NoError(t, err)
			assert.Equal(t, "proposed", got.Properties["title"])
			var named bool
			for _, rec := range f.aud.Records() {
				named = named || rec.Op == audit.OpUpdateEntity && rec.ProposedBy != nil &&
					rec.ProposedBy.ResolvedBy == "bob"
			}
			assert.True(t, named, "the apply's record names the reviewer who resolved")
		})
	}
}

func TestResolve_Refuses(t *testing.T) {
	setup := func(t *testing.T) (*fixture, *proposer.Reviewer, proposer.ResolveRequest) {
		t.Helper()
		f := newFixture(t)
		cs := f.conflicted(t)
		r, checker := f.newReviewer(t)
		checks, err := checker.Check(f.bob(t), selection(t, cs))
		require.NoError(t, err)
		return f, r, proposer.ResolveRequest{
			Changeset: cs.ID, Revision: cs.Revision, Seq: 1, Property: "title",
			Choice: proposals.ChoiceTakeProposed, Validator: checks[0].Rows[0].Version,
		}
	}
	raw := func(f *fixture) string {
		stored, _ := f.st.GetEntity(context.Background(), entity.Ref{ID: "T-1"})
		return string(store.VersionOf(stored))
	}
	t.Run("proposal mode", func(t *testing.T) {
		f, r, ask := setup(t)
		err := r.Resolve(writemode.With(f.bob(t), writemode.Propose), ask)
		_, forbidden := errors.AsType[*acl.ForbiddenError](err)
		assert.True(t, forbidden, "got %v", err)
		assert.Empty(t, f.stored(t, ask.Changeset).Ops[0].Resolved)
	})
	t.Run("a row changed since the check", func(t *testing.T) {
		f, r, ask := setup(t)
		_, err := f.mgr.PatchEntity(f.live(t), "T-1", entity.Patch{Properties: map[string]any{"points": 9}})
		require.NoError(t, err)
		err = r.Resolve(f.bob(t), ask)
		require.ErrorIs(t, err, store.ErrConflict)
		assert.NotContains(t, err.Error(), raw(f))
	})
	t.Run("a changeset changed since the reviewer saw it", func(t *testing.T) {
		f, r, ask := setup(t)
		ask.Revision--
		var refused *proposer.RefusedError
		require.ErrorAs(t, r.Resolve(f.bob(t), ask), &refused)
		assert.ErrorIs(t, refused, proposals.ErrChanged)
	})
	t.Run("one hunk taken", func(t *testing.T) {
		f, r, ask := setup(t)
		ask.Property, ask.Hunk = "", 1
		require.Error(t, r.Resolve(f.bob(t), ask))
	})
	t.Run("an unreadable row is not named", func(t *testing.T) {
		f, _, ask := setup(t)
		r, err := proposer.NewReviewer(proposer.ReviewDeps{Checker: goneRow{}, Store: f.props, Clock: f.clock})
		require.NoError(t, err)
		err = r.Resolve(f.bob(t), ask)
		require.ErrorIs(t, err, entitymanager.ErrEntityNotFound)
		assert.NotContains(t, err.Error(), "T-1")
		assert.Empty(t, f.stored(t, ask.Changeset).Ops[0].Resolved)
	})
	t.Run("nobody", func(t *testing.T) {
		_, r, ask := setup(t)
		assert.ErrorIs(t, r.Resolve(context.Background(), ask), proposer.ErrNoPrincipal)
	})
	t.Run("an unknown changeset", func(t *testing.T) {
		f, r, ask := setup(t)
		ask.Changeset = "CS-NONE22"
		var refused *proposer.RefusedError
		require.ErrorAs(t, r.Resolve(f.bob(t), ask), &refused)
	})
}

// TestResolve_NotInTheProposersView pins that what the proposer sees of a
// changeset holds nothing of a resolution.
func TestResolve_NotInTheProposersView(t *testing.T) {
	f := newFixture(t)
	cs := f.conflicted(t)
	r, checker := f.newReviewer(t)
	bob := f.bob(t)
	checks, err := checker.Check(bob, selection(t, cs))
	require.NoError(t, err)
	require.NoError(t, r.Resolve(bob, proposer.ResolveRequest{
		Changeset: cs.ID, Revision: cs.Revision, Seq: 1, Property: "title",
		Choice: proposals.ChoiceKeepLive, Validator: checks[0].Rows[0].Version,
	}))
	sum, changes, err := f.w.Describe(f.alice(t), f.rows(t, policyYAML), source, cs.ID)
	require.NoError(t, err)
	out, err := json.Marshal([]any{sum, changes})
	require.NoError(t, err)
	version := f.stored(t, cs.ID).Ops[0].Resolved[0].Version
	assert.NotContains(t, string(out), version)
	assert.NotContains(t, string(out), "bob")
	assert.NotContains(t, string(out), "keep-live")
}

// TestApplyOpsOf_CarriesResolutions pins that the stored resolutions reach
// Apply whole.
func TestApplyOpsOf_CarriesResolutions(t *testing.T) {
	f := newFixture(t)
	cs := f.conflicted(t)
	ops := selection(t, cs)
	require.Len(t, ops, 1)
	assert.Equal(t, entitymanager.ChangeSelected, ops[0].State)
	assert.Equal(t, map[string]any{"title": "stored title"}, ops[0].Base)
	assert.Equal(t, map[string]any{"title": "proposed"}, ops[0].Values)
	assert.Empty(t, ops[0].Resolved)

	cs.Ops[0].Resolved = []proposals.Resolution{
		{Property: "title", Choice: proposals.ChoiceKeepLive, Version: "raw", By: "bob"},
		{Hunk: 2, Choice: proposals.ChoiceKeepLive, Version: "raw2", By: "carol"},
	}
	ops = selection(t, cs)
	assert.Equal(t, []entitymanager.Resolution{
		{Conflict: entitymanager.Conflict{Property: "title"}, Choice: entitymanager.KeepLive, Version: "raw", By: "bob"},
		{Conflict: entitymanager.Conflict{Hunk: 2}, Choice: entitymanager.KeepLive, Version: "raw2", By: "carol"},
	}, ops[0].Resolved)
	cs.Ops[0].Resolved[0].Choice = proposals.ChoiceTakeProposed
	assert.Equal(t, entitymanager.TakeProposed, selection(t, cs)[0].Resolved[0].Choice)

	_, err := proposer.ApplyOpsOf(cs, []int{9})
	require.NoError(t, err, "a seq that is not there selects nothing")
	cs.Ops[0].State = proposals.OpRejected
	_, err = proposer.ApplyOpsOf(cs, []int{cs.Ops[0].Seq})
	require.Error(t, err)
}

// goneRow answers as the entity manager does for a row the reviewer cannot
// read.
type goneRow struct{}

func (goneRow) CheckResolution(_ context.Context, ref entity.Ref, _, _ string) (string, error) {
	return "", fmt.Errorf("%w: %s", entitymanager.ErrEntityNotFound, ref.ID)
}
