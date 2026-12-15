package appbuild

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// goneRows answers that every row is gone.
type goneRows struct{}

func (goneRows) Missing(_ context.Context, refs []entity.Ref) ([]entity.Ref, error) { return refs, nil }
func (goneRows) IDsNow(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (goneRows) StoredSpellings(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

// heldRefs is a proposal store that holds the row T-1.
type heldRefs struct{ erased int }

func (*heldRefs) StoredRefs(_ context.Context, after entity.Ref, _ int) ([]entity.Ref, error) {
	if after.ID != "" {
		return nil, nil
	}
	return []entity.Ref{{ID: "T-1", Face: entity.ImplicitFace}}, nil
}
func (*heldRefs) RenameEntity(context.Context, string, string, time.Time) error { return nil }
func (h *heldRefs) EraseEntity(context.Context, entity.Ref, time.Time) (int, error) {
	h.erased++
	return 1, nil
}

// TestProposalSweep_FollowsTheJournalFirst: while the journaled moves of a data
// migration cannot be carried out, the sweep erases nothing.
func TestProposalSweep_FollowsTheJournalFirst(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	held := &heldRefs{}
	sweeper, err := proposals.NewSweeper(proposals.SweepDeps{
		Store: held, Rows: goneRows{}, Clock: func() time.Time { return now },
		Erased: func(context.Context, entity.Ref, int) {},
	})
	require.NoError(t, err)
	down := errors.New("the journal cannot be read")
	followErr := error(nil)
	s := &proposalSweep{Sweeper: sweeper, follow: func(context.Context) error { return followErr }}
	_, err = s.Tick(t.Context())
	require.NoError(t, err)
	followErr = down
	now = now.Add(proposals.SecondLook)
	_, err = s.Tick(t.Context())
	require.ErrorIs(t, err, down)
	assert.Zero(t, held.erased)
	followErr = nil
	_, err = s.Tick(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, held.erased)
}
