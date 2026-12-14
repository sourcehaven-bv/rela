package proposer_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
)

const runID = "run-1"

// run returns a ctx of alice with a buffered session.
func (f *fixture) run(t *testing.T) (context.Context, *proposer.Session, *proposer.Call) {
	t.Helper()
	ctx := f.alice(t)
	s, err := f.w.OpenRun(ctx, "schedule:notes", proposer.RunChangesetID(runID))
	require.NoError(t, err)
	ctx, call := proposer.WithSession(ctx, s)
	return ctx, s, call
}

func (f *fixture) fill(ctx context.Context, t *testing.T) {
	t.Helper()
	got, err := f.w.CreateEntity(ctx, ticket("a"), entity.CreateOptions{})
	require.NoError(t, err)
	_, err = f.w.PatchEntity(ctx, got.Entity.ID, entity.Patch{Properties: map[string]any{"points": 1}})
	require.NoError(t, err)
	got, err = f.w.CreateEntity(ctx, ticket("b"), entity.CreateOptions{})
	require.NoError(t, err)
	require.Equal(t, "T-004", got.Entity.ID)
}

func TestFinish(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, call := f.run(t)
	f.fill(ctx, t)
	f.requireNone(t)
	require.Len(t, call.Receipts(), 3)
	assert.Equal(t, 3, call.Receipts()[2].Op)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	got, err := f.w.Finish(canceled, s, true)
	require.NoError(t, err, "a canceled ctx does not stop it")
	assert.Equal(t, proposer.RunChangesetID(runID), got.ID)
	assert.Equal(t, 3, got.Changes)
	cs := f.stored(t, got.ID)
	assert.Equal(t, proposals.StatusSubmitted, cs.Status)
	assert.Equal(t, t0.Add(proposer.SubmittedLifetime), cs.Expires)
	assert.Equal(t, "schedule:notes", cs.Source)
	for i, op := range cs.Ops {
		assert.Equal(t, call.Receipts()[i].Op, op.Seq, "the receipts stay right")
	}

	again, err := f.w.Finish(ctx, s, true)
	require.NoError(t, err)
	assert.Zero(t, again)
	_, err = f.w.PatchEntity(ctx, "T-1", setTitle("x"))
	require.ErrorContains(t, err, "no longer open")

	_, err = f.w.OpenRun(f.alice(t), "schedule:notes", got.ID)
	var already *proposer.AlreadyProposedError
	require.ErrorAs(t, err, &already, "a retry finds what was submitted")
	assert.Equal(t, got.ID, already.Changeset)
}

func TestFinish_DropsOnFailure(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.run(t)
	f.fill(ctx, t)
	got, err := f.w.Finish(ctx, s, false)
	require.NoError(t, err)
	assert.Zero(t, got)
	f.requireNone(t)
	got, err = f.w.Finish(ctx, s, true)
	require.NoError(t, err, "a deferred second call does not bring it back")
	assert.Zero(t, got)
	f.requireNone(t)
	assert.Empty(t, s.Created("T-003"))
}

func TestFinish_NoOps(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.run(t)
	got, err := f.w.Finish(ctx, s, true)
	require.NoError(t, err)
	assert.Zero(t, got)
	f.requireNone(t)
	assert.Zero(t, f.props.creates)
}

// TestFinish_LeavesNothing: when one of the steps fails, nothing stays.
func TestFinish_LeavesNothing(t *testing.T) {
	t.Parallel()
	broken := errors.New("connection reset")
	for name, tc := range map[string]struct {
		hook func(f *fixture)
		want error
	}{
		"append": {func(f *fixture) {
			f.props.set(func(h *hooked) { h.onAppend = func() error { return broken } })
		}, broken},
		"submit": {func(f *fixture) {
			f.props.set(func(h *hooked) { h.onTransition = func() error { return broken } })
		}, broken},
		"id taken": {func(f *fixture) {
			f.props.set(func(h *hooked) {
				h.afterAppend = func() {
					_ = f.st.CreateEntity(context.Background(), &entity.Entity{ID: "T-004", Type: "ticket"})
				}
			})
		}, proposals.ErrIDTaken},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			ctx, s, _ := f.run(t)
			f.fill(ctx, t)
			tc.hook(f)
			_, err := f.w.Finish(ctx, s, true)
			require.ErrorIs(t, err, tc.want)
			assert.NotContains(t, err.Error(), "connection reset")
			f.requireNone(t)
		})
	}
}

// TestFinish_LostAnswer: the submit was done, and only its answer got lost.
func TestFinish_LostAnswer(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.run(t)
	f.fill(ctx, t)
	f.props.lostAnswer = errors.New("connection reset")
	got, err := f.w.Finish(ctx, s, true)
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusSubmitted, got.Status)
}

func TestFinish_OtherAttempt(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.run(t)
	f.fill(ctx, t)
	ctx2, s2, _ := f.run(t)
	f.fill(ctx2, t)
	_, err := f.w.Finish(ctx, s, true)
	require.NoError(t, err)
	got, err := f.w.Finish(ctx2, s2, true)
	require.NoError(t, err, "the other attempt submitted the same run")
	assert.Equal(t, s.Changeset(), got.ID)
	list, _, err := f.w.List(ctx, "schedule:notes", "")
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

func TestFinish_OnlyTheOwnersBufferedSession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.run(t)
	f.fill(ctx, t)
	_, err := f.w.Finish(f.as(t, principal.Principal{User: "bob", Tool: principal.ToolMCP}), s, true)
	require.ErrorIs(t, err, proposer.ErrNoSession)
	f.requireNone(t)
	ctx, stored, _ := f.open(t)
	_, err = f.w.Finish(ctx, stored, true)
	require.Error(t, err)
	_, err = f.w.Finish(ctx, nil, true)
	require.Error(t, err)
}

// TestOpenRun_RemovesLeftOver: a crash between storing and submitting leaves
// an open changeset, which the retry replaces.
func TestOpenRun_RemovesLeftOver(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.run(t)
	f.fill(ctx, t)
	_, err := f.w.Finish(ctx, s, true)
	require.NoError(t, err)
	left := f.stored(t, s.Changeset())

	f = newFixture(t)
	left.Ops, left.Expires = nil, t0.Add(time.Hour)
	_, err = f.props.Create(context.Background(), left, t0)
	require.NoError(t, err)
	ctx, s, _ = f.run(t)
	f.requireNone(t)
	f.fill(ctx, t)
	got, err := f.w.Finish(ctx, s, true)
	require.NoError(t, err)
	assert.Equal(t, 3, got.Changes)
}

func TestSubmitAndWithdraw(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	id := s.Changeset()
	_, err := f.w.Submit(ctx, source, id)
	require.ErrorIs(t, err, proposals.ErrNotFound, "it is stored with its first change")
	_, err = f.w.PatchEntity(ctx, "T-1", entity.Patch{
		Properties: map[string]any{"title": "x"}, MetaUnset: []string{"points"},
	})
	require.NoError(t, err)

	got, err := f.w.Submit(ctx, source, id)
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusSubmitted, got.Status)
	assert.Equal(t, t0.Add(proposer.SubmittedLifetime), got.Expires)
	_, err = f.w.Submit(ctx, source, id)
	require.ErrorContains(t, err, "no longer open")
	_, err = f.w.PatchEntity(ctx, "T-1", setTitle("y"))
	require.ErrorContains(t, err, "no longer open", "the session notices")
	_, err = f.w.OpenChangeset(ctx, source, id)
	require.ErrorIs(t, err, proposals.ErrConflict)

	body := "edited by a person"
	_, err = f.props.EditOp(ctx, id, 1, []proposals.Value{{Property: "title", Proposed: []byte(`"secret edit"`)}}, nil,
		"carol", t0)
	require.NoError(t, err)
	_, changes, err := f.w.Describe(ctx, f.rows(t, policyYAML), source, id)
	require.NoError(t, err)
	assert.Equal(t, []proposer.Change{{
		Op: 1, Kind: "patch", Type: "ticket", Target: "T-1", Properties: []string{"title", "points"},
		State: proposals.OpPending,
	}}, changes)
	assert.NotContains(t, changes[0].Properties, body)

	require.NoError(t, f.w.Withdraw(ctx, source, id))
	assert.Equal(t, proposals.StatusWithdrawn, f.stored(t, id).Status)
	require.ErrorContains(t, f.w.Withdraw(ctx, source, id), "no longer be withdrawn")

	ctx, s, _ = f.open(t)
	require.NoError(t, f.w.DeleteRelation(ctx, entity.RelationKey{From: "T-1", Type: "depends-on", To: "T-2"}))
	_, changes, err = f.w.Describe(ctx, f.rows(t, policyYAML), source, s.Changeset())
	require.NoError(t, err)
	assert.Equal(t, "T-1 depends-on T-2", changes[0].Target)
	list, next, err := f.w.List(ctx, source, "")
	require.NoError(t, err)
	assert.Empty(t, next)
	require.Len(t, list, 2)
	_, _, err = f.w.List(ctx, source, "no cursor")
	require.ErrorContains(t, err, "first page")
	assert.Equal(t, 1, list[0].Changes)
	require.NoError(t, f.w.Withdraw(ctx, source, s.Changeset()))
	_, _, err = f.w.Describe(ctx, f.rows(t, policyYAML), source, s.Changeset())
	require.ErrorIs(t, err, proposals.ErrNotFound, "one that was never submitted is removed")
}

func TestSession_Created(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	for _, face := range []entity.Face{"draft", "published"} {
		_, err := f.w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": string(face)}},
			entity.CreateOptions{ID: "P-7", Face: face})
		require.NoError(t, err)
	}
	body := "text"
	_, err := f.w.PatchEntity(ctx, "P-7@draft", entity.Patch{
		Properties: map[string]any{"title": "later"}, Content: &body,
	})
	require.NoError(t, err)
	want := []*entity.Entity{
		{ID: "P-7", Type: "page", Face: "draft", Properties: map[string]any{"title": "later"}, Content: "text"},
		{ID: "P-7", Type: "page", Face: "published", Properties: map[string]any{"title": "published"}},
	}
	assert.Equal(t, want, s.Created("P-7"), "both faces, so a bare id is ambiguous")
	assert.Empty(t, s.Created("P-1"))
	reopened, err := f.w.OpenChangeset(ctx, source, s.Changeset())
	require.NoError(t, err)
	assert.Equal(t, want, reopened.Created("P-7"))
	s.Created("P-7")[0].Properties["title"] = "changed"
	assert.Equal(t, want, s.Created("P-7"), "the caller gets a copy")
}

func TestSession_Overlay(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	body := "new body"
	got, err := f.w.PatchEntity(ctx, "T-1", entity.Patch{
		Properties: map[string]any{"title": "new"}, MetaUnset: []string{"points"}, Content: &body,
		Rows: map[string][]entity.RowOp{"steps": {{Op: entity.RowInsert, Values: map[string]any{"text": "mine"}}}},
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"title": "new"}, got.Entity.Properties,
		"the rows hold stored ones, so they are left out")
	reopened, err := f.w.OpenChangeset(ctx, source, s.Changeset())
	require.NoError(t, err)

	for name, s := range map[string]*proposer.Session{"same": s, "reopened": reopened} {
		row := &entity.Entity{ID: "T-1", Type: "ticket", Content: "stored body", Properties: map[string]any{
			"title": "stored title", "points": 3, "steps": []any{},
		}}
		seen := s.Overlay(row)
		assert.Equal(t, "new", seen.Properties["title"], name)
		assert.NotContains(t, seen.Properties, "points", name)
		assert.Equal(t, "new body", seen.Content, name)
		assert.Len(t, seen.Properties["steps"], 2, name)
		assert.Equal(t, "stored title", row.Properties["title"], "%s: row is not changed", name)

		redacted := &entity.Entity{
			ID: "T-1", Type: "ticket", Properties: map[string]any{"points": 3}, Redacted: []string{"steps", "title"},
		}
		seen = s.Overlay(redacted)
		assert.Empty(t, seen.Properties, "%s: what is withheld stays so", name)
		seen = s.Overlay(&entity.Entity{ID: "T-1", Type: "ticket", Properties: map[string]any{}})
		assert.NotContains(t, seen.Properties, "steps", "%s: rows that came from stored ones", name)
		other := &entity.Entity{ID: "T-2", Type: "ticket", Properties: map[string]any{"title": "Two"}}
		assert.Equal(t, "Two", s.Overlay(other).Properties["title"], name)
		assert.Nil(t, s.Overlay(nil))
	}
}
