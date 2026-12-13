package scheduler

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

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

// TestForEach_ChildWriteMode switches the task to live after the run was
// queued and again after its children were: both keep the queued mode.
func TestForEach_ChildWriteMode(t *testing.T) {
	t.Parallel()
	ws := newForEachWorkspace(t, "P-1")
	task := digestTask()
	task.Writes = "propose"
	s, q, _ := newTestScheduler(t, ws, t0, task)
	var got []writemode.Mode
	s.engineRunner = func(ctx context.Context, _ TaskConfig) error {
		got = append(got, writemode.From(ctx))
		return nil
	}
	s.tick(context.Background())
	live := digestTask()
	s.config.Store(&Config{Tasks: []TaskConfig{live}})
	require.NoError(t, q.deliver(t, q.take()[0]))
	for _, child := range q.take() {
		require.NoError(t, q.deliver(t, child))
	}
	require.Equal(t, []writemode.Mode{writemode.Propose}, got)
}
