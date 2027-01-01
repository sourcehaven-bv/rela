package proposer_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
)

type summaryRows struct {
	proposer.RowReader
	admit bool
}

func (r summaryRows) AdmitsCandidate(context.Context, string, entity.Face) bool { return r.admit }

func TestReviewSummaryVisibility(t *testing.T) {
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	_, err := f.w.CreateEntity(ctx, ticket("new title"), entity.CreateOptions{})
	require.NoError(t, err)
	_, err = f.w.PatchEntity(ctx, "T-1", setTitle("changed title"))
	require.NoError(t, err)
	id := s.Changeset()
	policy, err := acl.LoadPolicyBytes([]byte(policyYAML))
	require.NoError(t, err)
	role := policy.Roles["agent"]
	role.Permissions = []string{acl.PermProposalsReview}
	policy.Roles["reviewer"] = role
	policy.Assignments["bob"] = "reviewer"
	d, err := acl.NewDeclarative(policy, aclstore.MustNewGraph(f.st), f.st)
	require.NoError(t, err)
	c, err := proposer.NewCloser(proposer.CloseDeps{Store: f.props, Policy: d, Clock: f.clock, Audit: f.aud})
	require.NoError(t, err)
	bob := acltest.Bind(f.bob(t), t, d)
	rows := summaryRows{f.rows(t, policyYAML), true}
	_, err = c.ReviewSummary(acltest.Bind(f.live(t), t, d), rows, id)
	require.ErrorIs(t, err, proposer.ErrSummaryDenied)
	_, err = c.ReviewSummary(bob, nil, id)
	require.ErrorContains(t, err, "requires a reader")
	_, err = c.ReviewSummary(bob, rows, "invalid/id")
	require.ErrorIs(t, err, proposals.ErrNotFound)
	_, err = c.ReviewSummary(bob, rows, id)
	require.ErrorIs(t, err, proposals.ErrNotFound)
	_, err = f.w.Submit(ctx, source, id)
	require.NoError(t, err)
	_, err = c.ReviewSummary(bob, summaryRows{brokenRows{}, true}, id)
	require.ErrorContains(t, err, "connection reset")
	got, err := c.ReviewSummary(bob, rows, id)
	require.NoError(t, err)
	require.Equal(t, id, got.ID)
	require.Zero(t, got.Hidden)
	require.Len(t, got.Changes, 2)
	for _, change := range got.Changes {
		require.Empty(t, change.PropertyNames)
	}
	require.Equal(t, "T-003", got.Changes[0].Target)
	require.Equal(t, "T-1", got.Changes[1].Target)
	rows.admit = false
	limited, err := c.ReviewSummary(bob, rows, id)
	require.NoError(t, err)
	require.Equal(t, 1, limited.Hidden)
	require.Equal(t, got.Changes[1:], limited.Changes)
	rows.RowReader = f.rows(t, "roles:\n  limited:\n    read: [note]\nassignments:\n  bob: limited\n")
	empty, err := c.ReviewSummary(bob, rows, id)
	require.ErrorIs(t, err, proposals.ErrNotFound)
	require.Zero(t, empty)
}
