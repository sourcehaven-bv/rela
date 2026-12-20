package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/datamigration"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/proposalstest"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

const keptSchema = `
entities:
  item:
    label: Item
    id_prefix: ITEM-
    id_type: manual
    properties: {title: {type: string}}
  person:
    label: Person
    id_type: manual
    properties: {title: {type: string}}
relations:
  follows: {from: [item], to: [item]}
`

// keptCLI is a project with proposals behind the bundles of the CLI.
type keptCLI struct {
	write *writeServices
	props proposals.Store
	root  string
	n     int
}

func newKeptCLI(t *testing.T) *keptCLI {
	t.Helper()
	k := &keptCLI{root: t.TempDir(), props: appbuildtest.ProposalStore(t)}
	require.NoError(t, os.MkdirAll(filepath.Join(k.root, ".rela"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(k.root, "metamodel.yaml"), []byte(keptSchema), 0o600))
	svc, err := appbuild.Discover(k.root, script.NewEngine(),
		append(backendtest.Options(t), appbuild.WithProposals(k.props))...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	b, err := newCLIBundles(svc)
	require.NoError(t, err)
	k.write = b.write
	return k
}

func keptCtx(t *testing.T) context.Context {
	t.Helper()
	return principal.With(t.Context(), principal.Principal{User: "ops", Tool: principal.ToolCLI})
}

// seed stores an entity below the hooks.
func (k *keptCLI) seed(t *testing.T, typ, id string) {
	t.Helper()
	e := entity.New(id, typ)
	e.Face = entity.ImplicitFace
	e.SetString("title", "secret")
	require.NoError(t, k.write.Store.CreateEntity(t.Context(), e))
}

// propose stores a changeset of who with ops, each with a copy of a stored title.
func (k *keptCLI) propose(t *testing.T, who proposals.Proposer, ops ...proposals.Op) string {
	t.Helper()
	k.n++
	now := time.Now()
	cs := proposalstest.NewChangeset(who, k.n)
	cs.Expires = now.Add(24 * time.Hour)
	cs, err := k.props.Create(t.Context(), cs, now)
	require.NoError(t, err)
	for i := range ops {
		if ops[i].Kind == proposals.OpPatch {
			ops[i].Values[0].Base = json.RawMessage(`"secret"`)
		}
	}
	_, err = k.props.Append(t.Context(), cs.ID, who, cs.Source, cs.Revision, ops, now)
	require.NoError(t, err)
	return cs.ID
}

func (k *keptCLI) raw(t *testing.T, id string) string {
	t.Helper()
	cs, err := k.props.Get(t.Context(), id, time.Now())
	require.NoError(t, err)
	out, err := json.Marshal(cs)
	require.NoError(t, err)
	return string(out)
}

func (k *keptCLI) run(t *testing.T, cmd func(context.Context, *writeServices) error) (string, error) {
	t.Helper()
	buf := captureOut(t)
	err := cmd(keptCtx(t), k.write)
	return buf.String(), err
}

func (k *keptCLI) purge(t *testing.T, cmd HistoryPurgeCmd) (string, error) {
	t.Helper()
	cmd.All, cmd.Reason, cmd.Yes = true, "request", cmd.Commit
	return k.run(t, func(ctx context.Context, svc *writeServices) error { return cmd.Run(ctx, svc, nil) })
}

var bot = proposals.Proposer{Identity: "bot", UserKey: "bot"}

func TestHistoryPurge_ErasesProposals(t *testing.T) {
	k := newKeptCLI(t)
	k.seed(t, "item", "ITEM-1")
	first := k.propose(t, bot, proposalstest.PatchOp("ITEM-1"))
	second := k.propose(t, bot, proposalstest.PatchOp("ITEM-1"))
	other := k.propose(t, bot, proposalstest.PatchOp("ITEM-2"))

	got, err := k.purge(t, HistoryPurgeCmd{ID: "ITEM-1"})
	require.NoError(t, err)
	assert.Contains(t, got, "2 proposal(s) hold content of ITEM-1")
	assert.Contains(t, k.raw(t, first), "secret", "a dry run changes nothing")

	got, err = k.purge(t, HistoryPurgeCmd{ID: "ITEM-1", Commit: true, ForceLive: true})
	require.NoError(t, err)
	assert.Contains(t, got, "Erased the content of ITEM-1 in 2 proposal(s)")
	assert.NotContains(t, k.raw(t, first), "secret")
	assert.NotContains(t, k.raw(t, second), "secret")
	assert.Contains(t, k.raw(t, other), "secret")
	_, err = k.write.Store.GetEntity(t.Context(), entity.Ref{ID: "ITEM-1", Face: entity.ImplicitFace})
	require.NoError(t, err, "the entity itself stays")

	got, err = k.purge(t, HistoryPurgeCmd{ID: "ITEM-1", Commit: true, ForceLive: true})
	require.NoError(t, err)
	assert.NotContains(t, got, "proposal(s)")
}

// failsOnce refuses the first erasure, and records the reasons it is given.
type failsOnce struct {
	proposalKeeper
	failed  bool
	reasons []string
}

func (f *failsOnce) fail(reason string) error {
	f.reasons = append(f.reasons, reason)
	if f.failed {
		return nil
	}
	f.failed = true
	return errors.New("the store is down")
}

func (f *failsOnce) Purge(ctx context.Context, ref entity.Ref, reason string) (int, error) {
	if err := f.fail(reason); err != nil {
		return 0, err
	}
	return f.proposalKeeper.Purge(ctx, ref, reason)
}

func (f *failsOnce) PurgeRelation(ctx context.Context, key entity.RelationKey, reason string) (int, error) {
	if err := f.fail(reason); err != nil {
		return 0, err
	}
	return f.proposalKeeper.PurgeRelation(ctx, key, reason)
}

// TestRelationHistoryPurge_ProposalsFirst: a purge that fails on the proposals
// leaves the versions. A run again then reaches the same lifetime.
func TestRelationHistoryPurge_ProposalsFirst(t *testing.T) {
	k := newKeptCLI(t)
	if k.write.Versions == nil {
		t.Skip("this backend keeps no versions")
	}
	k.seed(t, "item", "ITEM-1")
	k.seed(t, "item", "ITEM-2")
	key := entity.RelationKey{From: "ITEM-1", FromFace: entity.ImplicitFace, Type: "follows", To: "ITEM-2"}
	_, err := k.write.EntityManager.CreateRelation(keptCtx(t), key, entity.RelationOptions{})
	require.NoError(t, err)
	require.NoError(t, k.write.EntityManager.DeleteRelation(keptCtx(t), key))
	versions := func() int {
		metas, listErr := k.write.Versions.ListRelationVersions(t.Context(), store.RelationHistoryQuery{Key: key})
		require.NoError(t, listErr)
		return len(metas)
	}
	before := versions()
	require.Positive(t, before)
	failing := &failsOnce{proposalKeeper: k.write.Proposals}
	k.write.Proposals = failing
	cmd := RelationHistoryPurgeCmd{
		From: "ITEM-1", Type: "follows", To: "ITEM-2", All: true, Reason: "request", Commit: true, Yes: true,
		Lifetime: 1,
	}
	_, err = k.run(t, cmd.Run)
	require.ErrorContains(t, err, "run the purge again")
	assert.Equal(t, before, versions(), "nothing is purged when the proposals fail")
	_, err = k.run(t, cmd.Run)
	require.NoError(t, err)
	assert.Equal(t, []string{"request", "request"}, failing.reasons)
}

// TestHistoryPurge_ChecksFlagsFirst: also without versions, a purge needs a
// reason and one selector, and the reason reaches the erasure.
func TestHistoryPurge_ChecksFlagsFirst(t *testing.T) {
	k := newKeptCLI(t)
	k.seed(t, "item", "ITEM-1")
	k.propose(t, bot, proposalstest.PatchOp("ITEM-1"))
	failing := &failsOnce{proposalKeeper: k.write.Proposals, failed: true}
	k.write.Proposals = failing
	run := func(cmd HistoryPurgeCmd) error {
		_, err := k.run(t, func(ctx context.Context, svc *writeServices) error { return cmd.Run(ctx, svc, nil) })
		return err
	}
	require.ErrorContains(t, run(HistoryPurgeCmd{ID: "ITEM-1", All: true, Commit: true, Yes: true}), "--reason")
	require.ErrorContains(t, run(HistoryPurgeCmd{ID: "ITEM-1", Reason: "r", Commit: true, Yes: true}), "exactly one")
	relation := RelationHistoryPurgeCmd{From: "ITEM-1", Type: "follows", To: "ITEM-2", Commit: true, Yes: true}
	_, err := k.run(t, relation.Run)
	require.ErrorContains(t, err, "--reason")
	assert.Empty(t, failing.reasons)
	require.NoError(t, run(HistoryPurgeCmd{ID: "ITEM-1", All: true, Reason: "dpo-7", Commit: true, Yes: true,
		ForceLive: true}))
	assert.Equal(t, []string{"dpo-7"}, failing.reasons)
}

// TestHistoryPurge_AgainAfterAFailure: the first run removes the versions and then
// fails on the proposals. The second finds no version and still erases.
func TestHistoryPurge_AgainAfterAFailure(t *testing.T) {
	k := newKeptCLI(t)
	_, err := k.write.EntityManager.CreateEntity(keptCtx(t),
		&entity.Entity{Type: "item", Properties: map[string]any{"title": "secret"}}, entity.CreateOptions{ID: "ITEM-1"})
	require.NoError(t, err)
	id := k.propose(t, bot, proposalstest.PatchOp("ITEM-1"))
	k.write.Proposals = &failsOnce{proposalKeeper: k.write.Proposals}

	_, err = k.purge(t, HistoryPurgeCmd{ID: "ITEM-1", Commit: true, ForceLive: true})
	require.ErrorContains(t, err, "run the purge again")
	assert.Contains(t, k.raw(t, id), "secret")
	_, err = k.purge(t, HistoryPurgeCmd{ID: "ITEM-1", Commit: true, ForceLive: true})
	require.NoError(t, err)
	assert.NotContains(t, k.raw(t, id), "secret")
}

func TestHistoryPurge_WithoutProposals(t *testing.T) {
	k := newKeptCLI(t)
	k.seed(t, "item", "ITEM-1")
	k.write.Proposals = nil
	for _, commit := range []bool{false, true} {
		got, err := k.purge(t, HistoryPurgeCmd{ID: "ITEM-1", Commit: commit, ForceLive: true})
		require.NoError(t, err)
		assert.NotContains(t, got, "proposal")
	}
}

func TestRelationHistoryPurge_ErasesProposals(t *testing.T) {
	k := newKeptCLI(t)
	k.seed(t, "item", "ITEM-1")
	k.seed(t, "item", "ITEM-2")
	op := proposalstest.RelateOp("ITEM-1", "ITEM-2")
	op.Relation.Type = "follows"
	op.Relation.Values = []proposals.Value{{Property: "why", Proposed: json.RawMessage(`"secret"`)}}
	id := k.propose(t, bot, op)
	cmd := RelationHistoryPurgeCmd{From: "ITEM-1", Type: "follows", To: "ITEM-2", All: true, Reason: "request"}

	got, err := k.run(t, cmd.Run)
	require.NoError(t, err)
	assert.Contains(t, got, "proposals on this relation")
	assert.Contains(t, k.raw(t, id), "secret")
	cmd.Commit, cmd.Yes = true, true
	got, err = k.run(t, cmd.Run)
	require.NoError(t, err)
	assert.Contains(t, got, "in 1 proposal(s)")
	assert.NotContains(t, k.raw(t, id), "secret")
}

func TestProposalsForgetUser(t *testing.T) {
	k := newKeptCLI(t)
	ids := map[string]string{}
	for _, org := range []string{"", "acme"} {
		key, err := proposer.UserKey("alice", org)
		require.NoError(t, err)
		ids[org] = k.propose(t, proposals.Proposer{Identity: "client" + org, UserKey: key}, proposalstest.PatchOp("ITEM-1"))
	}
	got, err := k.run(t, (&ProposalsForgetUserCmd{User: "alice", Org: "acme"}).Run)
	require.NoError(t, err)
	assert.Contains(t, got, "Removed 1 proposal(s) of alice")
	_, err = k.props.Get(t.Context(), ids["acme"], time.Now())
	require.ErrorIs(t, err, proposals.ErrNotFound)
	assert.Contains(t, k.raw(t, ids[""]), "secret")

	got, err = k.run(t, (&ProposalsForgetUserCmd{User: "alice", Org: "acme"}).Run)
	require.NoError(t, err)
	assert.Contains(t, got, "No proposals were stored")

	k.write.Proposals = nil
	_, err = k.run(t, (&ProposalsForgetUserCmd{User: "alice"}).Run)
	require.ErrorContains(t, err, "no store of proposals")
}

func TestMigrateData_DropEntitiesErasesProposals(t *testing.T) {
	k := newKeptCLI(t)
	baselineEmpty(t, k.write)
	k.seed(t, "person", "PER-1")
	k.seed(t, "item", "ITEM-1")
	dropped := k.propose(t, bot, proposalstest.PatchOp("PER-1"))
	stays := k.propose(t, bot, proposalstest.PatchOp("ITEM-1"))

	to := *k.write.Meta
	to.Entities = map[string]metamodel.EntityDef{"item": k.write.Meta.Entities["item"]}
	writeMigrationShapes(t, k.root, "20261006120000-drop-people.yaml", k.write.Meta, &to,
		"  - drop_entities: {type: person}\n")
	k.write.Meta = &to
	_, err := k.run(t, (&MigrateDataCmd{}).Run)
	require.NoError(t, err)
	assert.Contains(t, k.raw(t, dropped), "secret", "a dry run changes nothing")
	_, err = k.run(t, (&MigrateDataCmd{Apply: true}).Run)
	require.NoError(t, err)
	assert.NotContains(t, k.raw(t, dropped), "secret")
	assert.Contains(t, k.raw(t, stays), "secret")
}

func TestNewCLIBundles_WithoutProposals(t *testing.T) {
	svc, _ := migrateTestServices(t, migrateTestMeta())
	assert.Nil(t, svc.Proposals)
	assert.Nil(t, datamigration.Deps{Proposals: svc.Proposals}.Proposals)
}
