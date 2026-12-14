package proposer_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
)

// countingPlanner counts the plans.
type countingPlanner struct {
	proposer.Planner

	calls atomic.Int64
}

func (p *countingPlanner) Plan(
	ctx context.Context, earlier []entitymanager.ChangeOp, op entitymanager.ChangeOp,
) (entitymanager.PlannedOp, error) {
	p.calls.Add(1)
	return p.Planner.Plan(ctx, earlier, op)
}

// TestFinish_LargestRun stores a run of [proposals.MaxOps] changes that fills
// most of [proposals.MaxChangesetBytes]. Every other change patches the entity
// that the one before it creates, so each plan builds on earlier ones. Without
// another writer each change is planned twice by Finish, and stored once.
func TestFinish_LargestRun(t *testing.T) {
	t.Parallel()
	const textBytes = 10_000
	f := newFixture(t)
	plan := &countingPlanner{Planner: f.deps.Planner}
	f.deps.Planner = plan
	var err error
	f.w, err = proposer.New(f.deps)
	require.NoError(t, err)
	ctx, s, _ := f.run(t)
	title, body := strings.Repeat("t", textBytes), strings.Repeat("b", textBytes)
	for range proposals.MaxOps / 2 {
		made, createErr := f.w.CreateEntity(ctx, ticket(title), entity.CreateOptions{})
		require.NoError(t, createErr)
		_, err = f.w.PatchEntity(ctx, made.Entity.ID, entity.Patch{Content: &body})
		require.NoError(t, err)
	}
	require.EqualValues(t, proposals.MaxOps, plan.calls.Load())
	_, err = f.w.PatchEntity(ctx, "T-1", setTitle("x"))
	require.ErrorContains(t, err, "is full")

	got, err := f.w.Finish(ctx, s, true)
	require.NoError(t, err)
	assert.Equal(t, proposals.MaxOps, got.Changes)
	assert.EqualValues(t, 3*proposals.MaxOps, plan.calls.Load())
	assert.Equal(t, 1, f.props.creates)
	assert.Len(t, f.props.appended, 1)
	assert.Greater(t, proposals.Size(f.stored(t, s.Changeset()).Ops), proposals.MaxChangesetBytes*9/10)
}
