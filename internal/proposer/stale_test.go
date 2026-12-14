package proposer_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
)

// noTickets reads pages only.
const noTickets = `
roles:
  agent: {read: [page]}
assignments: {alice: agent}
`

// drop deletes T-1, and tells the proposal store so.
func (f *fixture) drop(t *testing.T) {
	t.Helper()
	_, err := f.st.DeleteFamily(context.Background(), "T-1", true)
	require.NoError(t, err)
	require.NoError(t, f.props.MarkStale(context.Background(), "T-1", f.clock.Now()))
}

// seen is all that a proposer is told about one submitted changeset.
type seen struct {
	Submitted, Described, Listed proposer.Summary
	Changes                      []proposer.Change
	SubmitAgain, Reopen          string
	Withdraw                     error
	AfterWithdraw, AfterListed   proposer.Summary
	WithdrawAgain                string
}

// TestDeletedLooksHidden: every answer about a submitted changeset is the same
// whether its target is gone or the caller may not read it.
func TestDeletedLooksHidden(t *testing.T) {
	t.Parallel()
	never := func(*testing.T, *fixture) {}
	gone := func(t *testing.T, f *fixture) { t.Helper(); f.drop(t) }
	look := func(t *testing.T, policy string, before, after func(*testing.T, *fixture)) seen {
		t.Helper()
		f := newFixture(t)
		ctx, s, _ := f.open(t)
		_, err := f.w.PatchEntity(ctx, "T-1", setTitle("x"))
		require.NoError(t, err)
		id, rows := s.Changeset(), f.rows(t, policy)
		var out seen
		before(t, f)
		out.Submitted, err = f.w.Submit(ctx, source, id)
		require.NoError(t, err)
		f.clock.pass(time.Hour)
		after(t, f)
		out.Described, out.Changes, err = f.w.Describe(ctx, rows, source, id)
		require.NoError(t, err)
		list := func() proposer.Summary {
			found, _, listErr := f.w.List(ctx, source, "")
			require.NoError(t, listErr)
			require.Len(t, found, 1)
			return found[0]
		}
		out.Listed = list()
		_, err = f.w.Submit(ctx, source, id)
		require.Error(t, err)
		out.SubmitAgain = err.Error()
		_, err = f.w.OpenChangeset(ctx, source, id)
		require.Error(t, err)
		out.Reopen = err.Error()
		out.Withdraw = f.w.Withdraw(ctx, source, id)
		out.AfterWithdraw, _, err = f.w.Describe(ctx, rows, source, id)
		require.NoError(t, err)
		out.AfterListed = list()
		out.WithdrawAgain = f.w.Withdraw(ctx, source, id).Error()
		out.Submitted.ID, out.Described.ID, out.Listed.ID = "", "", ""
		out.AfterWithdraw.ID, out.AfterListed.ID = "", ""
		return out
	}

	hidden := look(t, noTickets, never, never)
	assert.Equal(t, proposals.StatusSubmitted, hidden.Described.Status)
	assert.Zero(t, hidden.Described.Expires)
	assert.Equal(t, 1, hidden.Described.Changes)
	require.NoError(t, hidden.Withdraw)
	assert.Equal(t, proposals.StatusWithdrawn, hidden.AfterWithdraw.Status)
	assert.Equal(t, hidden, look(t, policyYAML, never, gone), "deleted after it was submitted")
	assert.Equal(t, hidden, look(t, noTickets, never, gone), "deleted while the caller could not read it")
	assert.Equal(t, hidden, look(t, policyYAML, gone, never), "deleted before it was submitted")

	readable := look(t, policyYAML, never, never)
	assert.Equal(t, proposals.StatusSubmitted, readable.Described.Status)
	assert.Equal(t, t0.Add(proposer.SubmittedLifetime), readable.Described.Expires)
	assert.Equal(t, hidden.Listed, readable.Listed)
}

// TestDescribe_OwnCreateShowsStale: the caller chose the new id itself.
func TestDescribe_OwnCreateShowsStale(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	_, err := f.w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": "x"}},
		entity.CreateOptions{ID: "P-7", Face: "draft"})
	require.NoError(t, err)
	_, err = f.w.Submit(ctx, source, s.Changeset())
	require.NoError(t, err)
	require.NoError(t, f.props.MarkStale(ctx, "P-7", t0))
	sum, _, err := f.w.Describe(ctx, f.rows(t, policyYAML), source, s.Changeset())
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusStale, sum.Status)
	assert.Equal(t, t0.Add(proposals.MaxUnreviewedLifetime), sum.Expires)
}

// TestDescribe_DeleteEndsReview: a delete can end the review of a changeset of
// which a person decided the rest. It looks as undecided as with a hidden entity
// that still exists. Without a delete, the decision shows.
func TestDescribe_DeleteEndsReview(t *testing.T) {
	t.Parallel()
	look := func(t *testing.T, policy string, reject []int, gone bool) proposer.Summary {
		t.Helper()
		f := newFixture(t)
		ctx, s, _ := f.open(t)
		for _, id := range []string{"T-1", "T-2"} {
			_, err := f.w.PatchEntity(ctx, id, setTitle("x"))
			require.NoError(t, err)
		}
		_, err := f.w.Submit(ctx, source, s.Changeset())
		require.NoError(t, err)
		_, err = f.props.RejectOps(ctx, s.Changeset(), reject, "carol", t0.Add(time.Hour), t0)
		require.NoError(t, err)
		if gone {
			f.drop(t)
		}
		sum, _, err := f.w.Describe(ctx, f.rows(t, policy), source, s.Changeset())
		require.NoError(t, err)
		found, _, err := f.w.List(ctx, source, "")
		require.NoError(t, err)
		assert.Equal(t, []proposer.Summary{sum}, found)
		sum.ID = ""
		return sum
	}
	hidden := look(t, noTickets, []int{2}, false)
	assert.Equal(t, proposals.StatusSubmitted, hidden.Status)
	assert.Zero(t, hidden.Expires)
	assert.Equal(t, hidden, look(t, policyYAML, []int{2}, true), "deleted")
	assert.Equal(t, hidden, look(t, noTickets, []int{2}, true), "deleted while hidden")

	decided := look(t, noTickets, []int{1, 2}, false)
	assert.Equal(t, proposals.StatusRejected, decided.Status)
	assert.Zero(t, decided.Expires)
}

// TestFinish_StaleAtOnce: the answer about a run does not tell either, also
// when the one of the store got lost.
func TestFinish_StaleAtOnce(t *testing.T) {
	t.Parallel()
	for _, lost := range []bool{false, true} {
		f := newFixture(t)
		ctx, s, _ := f.run(t)
		_, err := f.w.PatchEntity(ctx, "T-1", setTitle("x"))
		require.NoError(t, err)
		if lost {
			f.props.lostAnswer, f.props.beforeLost = context.DeadlineExceeded, func() { f.drop(t) }
		} else {
			f.props.onTransition = func() error { f.drop(t); return nil }
		}
		got, err := f.w.Finish(ctx, s, true)
		require.NoError(t, err)
		assert.Equal(t, proposals.StatusStale, f.stored(t, s.Changeset()).Status)
		assert.Equal(t, proposals.StatusSubmitted, got.Status)
		assert.Equal(t, t0.Add(proposer.SubmittedLifetime), got.Expires)
	}
}
