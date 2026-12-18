package scheduler

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

func TestParseConfig_Writes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, body string
		want       writemode.Mode
		wantErr    string
	}{
		{"default", "{name: a, script: a.lua, every: day}", writemode.Live, ""},
		{"live", "{name: a, script: a.lua, every: day, writes: live}", writemode.Live, ""},
		{"propose", "{name: a, script: a.lua, every: day, writes: propose}", writemode.Propose, ""},
		{"unknown", "{name: a, script: a.lua, every: day, writes: no}", 0, "unknown write mode"},
		{"misspelled key", "{name: a, script: a.lua, every: day, write: propose}", 0, "field write not found"},
		{"template", "{name: a, template: a.md, every: day, for_each: {entity_type: t}, writes: propose}", 0, "needs a script"},
		{
			"for_each", "{name: a, script: a.lua, every: day, for_each: {entity_type: t}, writes: propose}", 0,
			"cannot be combined with for_each",
		},
		{
			"name too long", "{name: " + strings.Repeat("a", 300) + ", script: a.lua, every: day, writes: propose}", 0,
			"a task that proposes has a name of at most",
		},
		{"long name of a live task", "{name: " + strings.Repeat("a", 300) + ", script: a.lua, every: day}", writemode.Live, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := ParseConfig([]byte("tasks:\n  - " + tc.body + "\n"))
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, cfg.Tasks[0].WriteMode())
		})
	}
}

// TestRunTaskJob_WriteMode pins that the mode survives the queue and that the
// stricter of the queued and the current mode wins.
func TestRunTaskJob_WriteMode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		queued, live string
		drop, remove bool
		want         writemode.Mode
	}{
		{name: "live", want: writemode.Live},
		{name: "propose", queued: "propose", live: "propose", want: writemode.Propose},
		{name: "switched to propose while queued", live: "propose", want: writemode.Propose},
		{name: "switched to live while queued", queued: "propose", want: writemode.Propose},
		{name: "old job follows the task", live: "propose", drop: true, want: writemode.Propose},
		{name: "old job of a live task", drop: true, want: writemode.Live},
		{name: "old job of a removed task", drop: true, remove: true, want: writemode.Propose},
		{name: "live job of a removed task", remove: true, want: writemode.Live},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := TaskConfig{Name: "t", Script: "t.lua", Every: dailySchedule(), Writes: tc.queued}
			s, q, _ := newTestScheduler(t, newMockWorkspace(t), t0, task)
			got := writemode.Mode(9)
			s.engineRunner = func(ctx context.Context, _ TaskConfig) error {
				got = writemode.From(ctx)
				return nil
			}
			s.tick(context.Background())
			job := q.take()[0]
			if tc.drop {
				delete(job.Payload, payloadWrites)
			}
			task.Writes = tc.live
			next := &Config{Tasks: []TaskConfig{task}}
			if tc.remove {
				next = &Config{}
			}
			s.config.Store(next)
			require.NoError(t, q.deliver(t, job))
			require.Equal(t, tc.want, got)
		})
	}
}

// TestForEach_CannotPropose pins that a for_each script refuses to start in
// proposal mode, however it got there: a task switched to propose, and a
// client baseline of the subject.
func TestForEach_CannotPropose(t *testing.T) {
	t.Parallel()
	t.Run("expansion", func(t *testing.T) {
		t.Parallel()
		ws := newForEachWorkspace(t, "P-1")
		s, q, _ := newTestScheduler(t, ws, t0, digestTask())
		s.tick(context.Background())
		task := digestTask()
		task.Writes = "propose"
		s.config.Store(&Config{Tasks: []TaskConfig{task}})
		require.ErrorIs(t, q.deliver(t, q.take()[0]), errForEachProposes)
		require.Empty(t, q.take(), "no child is queued")
	})
	t.Run("child", func(t *testing.T) {
		t.Parallel()
		ws := newForEachWorkspace(t, "P-1")
		s, q, _ := newTestScheduler(t, ws, t0, digestTask())
		rec := &recorder{}
		s.engineRunner = rec.run
		s.bind = proposeAsSubject
		s.tick(context.Background())
		require.NoError(t, q.deliver(t, q.take()[0]))
		require.ErrorIs(t, q.deliver(t, q.take()[0]), errForEachProposes)
		require.Zero(t, rec.count())
	})
}

// proposeAsSubject binds the subject of the for_each tests in proposal mode, as
// a client baseline does.
func proposeAsSubject(ctx context.Context) (context.Context, error) {
	if principal.From(ctx).User == "user:P-1" {
		ctx = writemode.With(ctx, writemode.Propose)
	}
	return ctx, nil
}
