package appbuild_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/scheduler"
	"github.com/Sourcehaven-BV/rela/internal/script"
)

const proposeSchema = `
entities:
  note:
    label: Note
    id_type: short
    id_prefix: "NOTE-"
    properties:
      title: {type: string, required: true}
      runs: {type: string}
  job:
    label: Job
    id_type: sequential
    id_prefix: "JOB-"
    properties:
      title: {type: string, required: true}
relations:
  follows: {from: [note], to: [note]}
`

// proposeScript creates two notes, links them and reads the first one back.
const proposeScript = `
local a = rela.create_entity("note", { title = "first" })
local b = rela.create_entity("note", { title = "second" })
rela.create_relation(b.id, "follows", a.id)
local changed = rela.update_entity(a.id, { runs = "1" })
assert(changed.properties.runs == "1" and changed.properties.title == "first", "a write returns the proposed row")
assert(#rela.list_entities("note") == 0, "a read shows the graph")
`

// proposingProject opens a project whose task "tick" proposes what luaSource
// writes, through production wiring with the proposals in the returned store.
func proposingProject(t *testing.T, luaSource string) (string, *appbuild.Services, proposals.Store) {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "scripts"), 0o750))
	for name, body := range map[string]string{
		"schema.yaml":      proposeSchema,
		"schedules.yaml":   "tasks:\n  - {name: tick, script: tick.lua, every: 1h, writes: propose}\n",
		"scripts/tick.lua": luaSource,
	} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0o600))
	}
	kept := appbuildtest.ProposalStore(t)
	svc, err := appbuild.Discover(root, script.NewEngine(),
		append(backendtest.Options(t), appbuild.WithProposals(kept))...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	return root, svc, kept
}

func allChangesets(t *testing.T, st proposals.Store) []proposals.Summary {
	t.Helper()
	found, next, err := st.List(context.Background(), proposals.Filter{}, proposals.Page{Limit: 50}, time.Now())
	require.NoError(t, err)
	require.Empty(t, next)
	return found
}

func TestScheduler_Propose_EndToEnd(t *testing.T) {
	_, svc, kept := proposingProject(t, proposeScript)
	runScheduler(t, svc)

	require.Zero(t, tickState(t, svc).Failures)
	assert.Empty(t, listNotes(t, svc), "nothing is written to the graph")
	found := allChangesets(t, kept)
	require.Len(t, found, 1)
	assert.Equal(t, proposals.StatusSubmitted, found[0].Status)
	assert.Equal(t, "schedule:tick", found[0].Source)
	cs, err := kept.Get(context.Background(), found[0].ID, time.Now())
	require.NoError(t, err)
	require.Len(t, cs.Ops, 4)
	require.NotNil(t, cs.Ops[2].Relation)
	assert.Equal(t, cs.Ops[1].Target.ID, cs.Ops[2].Relation.From.ID)
	assert.Equal(t, cs.Ops[0].Target.ID, cs.Ops[2].Relation.To)
}

// TestScheduler_Propose_HoldsItsIDs pins that a live create does not take the
// id of a proposed one.
func TestScheduler_Propose_HoldsItsIDs(t *testing.T) {
	_, svc, kept := proposingProject(t, `rela.create_entity("job", { title = "proposed" })`)
	runScheduler(t, svc)
	found := allChangesets(t, kept)
	require.Len(t, found, 1)
	cs, err := kept.Get(context.Background(), found[0].ID, time.Now())
	require.NoError(t, err)
	require.Len(t, cs.Ops, 1)

	ctx := principal.With(context.Background(), principal.Principal{User: "alice", Tool: "test"})
	live, err := svc.EntityManager().CreateEntity(ctx,
		&entity.Entity{Type: "job", Properties: map[string]any{"title": "live"}}, entity.CreateOptions{})
	require.NoError(t, err)
	assert.NotEqual(t, cs.Ops[0].Target.ID, live.Entity.ID)
}

func TestScheduler_Propose_FailedScriptStoresNothing(t *testing.T) {
	_, svc, kept := proposingProject(t, proposeScript+`error("too late")`)
	runScheduler(t, svc)

	assert.Equal(t, 1, tickState(t, svc).Failures)
	assert.Empty(t, listNotes(t, svc))
	assert.Empty(t, allChangesets(t, kept))
}

// TestScheduler_Propose_RepeatedRun repeats a run whose outcome was lost
// after it submitted its changes. The repeat succeeds without running the
// script.
func TestScheduler_Propose_RepeatedRun(t *testing.T) {
	root, svc, kept := proposingProject(t, proposeScript)
	ctx := context.Background()
	data, err := svc.Config().Load(ctx, scheduler.ConfigFile)
	require.NoError(t, err)
	cfg, err := scheduler.ParseConfig(data)
	require.NoError(t, err)
	s, err := scheduler.NewWithQueue(cfg, script.NewEngine(), svc.Scheduler(), appbuild.MustIdentityBinder(svc),
		discardTestLogger())
	require.NoError(t, err)
	settled := func() bool { return schedulerSettled(svc) }
	runUntil(t, s, settled, "the first run did not complete")
	require.Len(t, allChangesets(t, kept), 1)

	_, err = svc.Scheduler().SchedulerState().Prune(ctx, time.Now().Add(time.Hour))
	require.NoError(t, err)
	source := filepath.Join(root, "scripts", "tick.lua")
	require.NoError(t, os.WriteFile(source, []byte(`error("ran again")`), 0o600))
	runUntil(t, s, settled, "the repeated run did not complete")
	assert.Zero(t, tickState(t, svc).Failures, "the script must not run again")
	assert.Len(t, allChangesets(t, kept), 1)
}

// TestReassembly_KeepsProposals pins that a config reload keeps the proposals
// and the rate limit, also when its options do not name them.
func TestReassembly_KeepsProposals(t *testing.T) {
	_, svc, _ := proposingProject(t, proposeScript)
	base, err := appbuild.NewSharedBase(svc.Base().Config())
	require.NoError(t, err)
	next, err := base.ForReassembly(svc).Assemble(svc.Store(), svc.Searcher(), svc.VisibleSearcher(), nil)
	require.NoError(t, err)
	t.Cleanup(next.CloseAssembly)
	require.NotNil(t, appbuild.Proposals(next))
	assert.Same(t, appbuild.ProposalLimiter(svc), appbuild.ProposalLimiter(next))
}

// TestProposals_OffByDefault pins that no service proposes without the option,
// and that a proposing task then fails and writes nothing.
func TestProposals_OffByDefault(t *testing.T) {
	root := writeSchedulerProject(t, proposeScript)
	require.NoError(t, os.WriteFile(filepath.Join(root, "schedules.yaml"),
		[]byte("tasks:\n  - {name: tick, script: tick.lua, every: 1h, writes: propose}\n"), 0o600))
	svc, err := discover(t, root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	require.Nil(t, appbuild.Proposals(svc))
	require.Nil(t, svc.Scheduler().RunProposer())

	runScheduler(t, svc)
	assert.Equal(t, 1, tickState(t, svc).Failures)
	assert.Empty(t, listNotes(t, svc))
}
