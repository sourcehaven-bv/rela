package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
)

// fakeProposer records how a run opened and ended its proposal.
type fakeProposer struct {
	stubMutator

	openErr, finishErr error
	opened             []string
	finished           []bool
}

func (f *fakeProposer) OpenRun(_ context.Context, source, id string) (*proposer.Session, error) {
	f.opened = append(f.opened, source+" "+id)
	if f.openErr != nil {
		return nil, f.openErr
	}
	return &proposer.Session{}, nil
}

func (f *fakeProposer) Finish(_ context.Context, _ *proposer.Session, ok bool) (proposer.Summary, error) {
	f.finished = append(f.finished, ok)
	return proposer.Summary{}, f.finishErr
}

func TestRunProposing(t *testing.T) {
	t.Parallel()
	task := TaskConfig{Name: "nightly", Script: "n.lua", attempt: "r0"}
	tests := []struct {
		name               string
		openErr, finishErr error
		scriptErr          error
		panics             bool
		wantRuns           int
		wantFinished       []bool
		wantErr            string
	}{
		{name: "success", wantRuns: 1, wantFinished: []bool{true, false}},
		{name: "script fails", scriptErr: errBoom, wantRuns: 1, wantFinished: []bool{false}, wantErr: "boom"},
		{name: "script panics", panics: true, wantRuns: 1, wantFinished: []bool{false}},
		{name: "already proposed", openErr: &proposer.AlreadyProposedError{Changeset: "CS-1"}},
		{name: "no room", openErr: errors.New("too many wait"), wantErr: "the task did not start: too many wait"},
		{
			name: "not stored", finishErr: errBoom, wantRuns: 1, wantFinished: []bool{true, false},
			wantErr: "the changes of the task were not proposed: boom",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, _, _ := newTestScheduler(t, newMockWorkspace(t), t0, task)
			w := &fakeProposer{openErr: tc.openErr, finishErr: tc.finishErr}
			runs := 0
			run := func(_ context.Context, deps lua.WriteDeps) error {
				runs++
				assert.Same(t, w, deps.EntityManager, "the script has no live writer")
				assert.NotNil(t, deps.Proposed)
				if tc.panics {
					panic("boom")
				}
				return tc.scriptErr
			}
			call := func() error {
				return s.runProposing(context.Background(), w, task, lua.WriteDeps{EntityManager: stubMutator{}}, run)
			}
			switch {
			case tc.panics:
				assert.Panics(t, func() { _ = call() })
			case tc.wantErr != "":
				require.EqualError(t, call(), tc.wantErr)
			default:
				require.NoError(t, call())
			}
			assert.Equal(t, tc.wantRuns, runs)
			assert.Equal(t, tc.wantFinished, w.finished)
			assert.Equal(t, []string{"schedule:nightly " + proposer.RunChangesetID(attemptKey(task))}, w.opened)
		})
	}
	t.Run("no attempt", func(t *testing.T) {
		t.Parallel()
		s, _, _ := newTestScheduler(t, newMockWorkspace(t), t0, task)
		w := &fakeProposer{}
		err := s.runProposing(context.Background(), w, TaskConfig{Name: "nightly"}, lua.WriteDeps{}, nil)
		require.ErrorContains(t, err, "without the attempt")
		assert.Empty(t, w.opened)
	})
}

// TestAttemptKey pins that a retry after a failure and after a lost run keeps
// the key of the run, and that the next scheduled run has another one.
func TestAttemptKey(t *testing.T) {
	t.Parallel()
	ws := newMockWorkspace(t)
	task := TaskConfig{Name: "t", Script: "t.lua", Every: intervalSchedule(time.Hour), Writes: "propose"}
	s, q, c := newTestScheduler(t, ws, t0, task)
	var keys []string
	var fail error
	s.engineRunner = func(_ context.Context, task TaskConfig) error {
		keys = append(keys, attemptKey(task))
		return fail
	}
	step := func(wait time.Duration) {
		c.Advance(wait)
		s.tick(context.Background())
		err := q.deliver(t, q.take()[0])
		require.ErrorIs(t, err, fail)
	}
	fail = errBoom
	step(0)
	step(maxRetryDelay)
	c.Advance(maxRetryDelay)
	s.tick(context.Background())
	require.Len(t, q.take(), 1, "the job of this run is lost")
	c.Advance(queuedLease + time.Minute)
	s.tick(context.Background())
	fail = nil
	step(maxRetryDelay)
	step(2 * time.Hour)
	step(2 * time.Hour)

	require.Len(t, keys, 5)
	assert.Equal(t, keys[0], keys[1])
	assert.Equal(t, keys[0], keys[2], "also after a lost run")
	assert.NotEqual(t, keys[2], keys[3])
	assert.NotEqual(t, keys[3], keys[4])

	task.attempt = "r0"
	other := task
	other.RunAs = "system:other"
	assert.NotEqual(t, attemptKey(task), attemptKey(other))
}

// TestAttemptKey_StateGone pins that a run of a task whose state is gone does
// not share the key of an earlier run.
func TestAttemptKey_StateGone(t *testing.T) {
	t.Parallel()
	keys := map[string]bool{}
	for range 2 {
		task := TaskConfig{Name: "t", Script: "t.lua", Every: intervalSchedule(time.Hour), Writes: "propose"}
		s, q, _ := newTestScheduler(t, newMockWorkspace(t), t0, task)
		s.engineRunner = func(_ context.Context, task TaskConfig) error {
			keys[attemptKey(task)] = true
			return nil
		}
		s.tick(context.Background())
		require.NoError(t, q.deliver(t, q.take()[0]))
	}
	assert.Len(t, keys, 2)
}
