//go:build sqlite

package appbuild_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// TestSQLiteSweptVersionCreditsThePrincipal is BUG-07DNNY end to end: a write
// through the assembled entitymanager, carrying the principal an MCP or HTTP
// request stamps, must reach history under that principal once the sweep
// captures it. The store-level contract is pinned by
// storetest.RunSweepAttributionTests; this pins the wiring that feeds it.
func TestSQLiteSweptVersionCreditsThePrincipal(t *testing.T) {
	t.Setenv("RELA_VERSION_SWEEP_INTERVAL", "20ms")
	t.Setenv("RELA_VERSION_SWEEP_IDLE", "1ms")

	svc, err := discover(t, writeMinimalProject(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })

	editor := principal.Principal{User: "alice", Tool: principal.ToolMCP}
	ctx := principal.With(context.Background(), editor)
	e := entity.New("", "doc")
	e.SetString("title", "attributed")
	created, err := svc.EntityManager().CreateEntity(ctx, e, entity.CreateOptions{})
	require.NoError(t, err)
	id := created.Entity.ID

	var metas []store.VersionMeta
	require.Eventually(t, func() bool {
		metas, err = svc.Versions().ListVersions(context.Background(), entity.Ref{ID: id})
		return err == nil && len(metas) == 1
	}, 5*time.Second, 20*time.Millisecond, "the sweep never captured %s", id)
	require.Equal(t, editor.User, metas[0].PrincipalUser)
	require.Equal(t, editor.Tool, metas[0].PrincipalTool)
}

// copyProjectYAML declares a cross-entity copy from a faced page to a faceless
// note, the shape whose source is a different row.
const copyProjectYAML = `version: "1.0"
entities:
  page:
    label: Page
    id_prefix: "PAGE-"
    id_type: sequential
    faces:
      live: {}
    properties:
      title: {type: string}
  note:
    label: Note
    id_prefix: "NOTE-"
    id_type: sequential
    properties:
      title: {type: string}
copies:
  note-from-page:
    from: page@live
    to: note
    fields:
      title: "{{new.title}}"
`

// TestSQLiteSweptCopyNamesItsSource is BUG-YC5Z07 end to end: a copy through
// the assembled entitymanager must reach sqlite history marked as a copy of
// its source once the sweep captures it. The store-level contract is pinned by
// storetest.RunSweepOriginTests; this pins the wiring that feeds it.
func TestSQLiteSweptCopyNamesItsSource(t *testing.T) {
	t.Setenv("RELA_VERSION_SWEEP_INTERVAL", "20ms")
	t.Setenv("RELA_VERSION_SWEEP_IDLE", "1ms")

	root := writeMinimalProject(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "metamodel.yaml"), []byte(copyProjectYAML), 0o644))
	svc, err := discover(t, root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })

	ctx := principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolMCP})
	page := entity.New("", "page")
	page.SetString("title", "published")
	created, err := svc.EntityManager().CreateEntity(ctx, page, entity.CreateOptions{Face: "live"})
	require.NoError(t, err)
	source := created.Entity.ID
	_, err = svc.EntityManager().CopyState(ctx, entitymanager.CopyRequest{
		Definition: "note-from-page", SourceID: source, TargetID: "NOTE-1",
	})
	require.NoError(t, err)

	var metas []store.VersionMeta
	require.Eventually(t, func() bool {
		metas, err = svc.Versions().ListVersions(context.Background(), entity.Ref{ID: "NOTE-1"})
		return err == nil && len(metas) == 1
	}, 5*time.Second, 20*time.Millisecond, "the sweep never captured NOTE-1")
	require.Equal(t, store.OriginCopy, metas[0].Origin.Kind)
	require.Equal(t, "note-from-page", metas[0].Origin.Definition)
	require.Equal(t, source+"@live", metas[0].Origin.SourceLabel())
	require.Equal(t, "alice", metas[0].PrincipalUser)
}

// TestSQLiteVersionsNameTheProposer is TKT-OS513VI end to end: a change made
// under an accepted proposal reaches history with the reviewer as author and
// the proposer beside it, swept (create) and captured at once (delete).
func TestSQLiteVersionsNameTheProposer(t *testing.T) {
	t.Setenv("RELA_VERSION_SWEEP_INTERVAL", "20ms")
	t.Setenv("RELA_VERSION_SWEEP_IDLE", "1ms")
	svc, err := discover(t, writeMinimalProject(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })

	ctx := audit.WithProposal(
		principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolDataEntry}),
		audit.Proposal{Changeset: "CS-1", Identity: "bot-id", User: "bot", Tool: principal.ToolMCP})
	e := entity.New("", "doc")
	e.SetString("title", "proposed")
	created, err := svc.EntityManager().CreateEntity(ctx, e, entity.CreateOptions{})
	require.NoError(t, err)
	ref := entity.Ref{ID: created.Entity.ID}
	versions := func(n int) []store.VersionMeta {
		t.Helper()
		var metas []store.VersionMeta
		require.Eventually(t, func() bool {
			metas, err = svc.Versions().ListVersions(context.Background(), ref)
			return err == nil && len(metas) == n
		}, 5*time.Second, 20*time.Millisecond)
		return metas
	}
	versions(1)
	_, err = svc.EntityManager().DeleteEntity(ctx, ref.ID, true)
	require.NoError(t, err)
	for _, m := range versions(2) {
		require.Equal(t, store.Proposal{Changeset: "CS-1", User: "bot", Tool: principal.ToolMCP}, m.Proposal, m.Op)
		require.Equal(t, "alice", m.PrincipalUser)
	}
}

// TestSQLiteRelationVersionsNameTheProposer covers what the manager captures
// for relations under an accepted proposal: the removal of an edge, the
// source update that removal triggers, and the re-keyed edge of a rename.
func TestSQLiteRelationVersionsNameTheProposer(t *testing.T) {
	t.Setenv("RELA_VERSION_SWEEP_INTERVAL", "20ms")
	t.Setenv("RELA_VERSION_SWEEP_IDLE", "1ms")
	root := writeMinimalProject(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "metamodel.yaml"), []byte(`version: "1.0"
entities:
  task:
    label: Task
    id_type: manual
    properties:
      title: {type: string}
      linked: {type: string}
relations:
  needs: {from: [task], to: [task]}
`), 0o644))
	writeFile(t, root, "flows.yaml", `triggers:
  mark-unlinked:
    on: {relation_removed: needs}
    outputs:
      - set: {properties: {linked: "no"}}
`)
	svc, err := discover(t, root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	m := svc.EntityManager()

	direct := principal.With(context.Background(), principal.Principal{User: "carol", Tool: principal.ToolCLI})
	ctx := audit.WithProposal(
		principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolDataEntry}),
		audit.Proposal{Changeset: "CS-1", User: "bot", Tool: principal.ToolMCP})
	want := store.Proposal{Changeset: "CS-1", User: "bot", Tool: principal.ToolMCP}
	for _, id := range []string{"T-1", "T-2", "T-3"} {
		e := entity.New("", "task")
		e.SetString("title", id)
		_, err = m.CreateEntity(direct, e, entity.CreateOptions{ID: id})
		require.NoError(t, err)
	}
	removed := entity.RelationKey{From: "T-1", Type: "needs", To: "T-2"}
	kept := entity.RelationKey{From: "T-1", Type: "needs", To: "T-3"}
	for _, k := range []entity.RelationKey{removed, kept} {
		_, err = m.CreateRelation(direct, k, entity.RelationOptions{})
		require.NoError(t, err)
	}
	last := func(k entity.RelationKey, op store.VersionOp) store.RelationVersionMeta {
		t.Helper()
		var got store.RelationVersionMeta
		require.Eventually(t, func() bool {
			metas, lErr := svc.Versions().ListRelationVersions(context.Background(), store.RelationHistoryQuery{Key: k})
			if lErr != nil {
				return false
			}
			for i := len(metas) - 1; i >= 0; i-- {
				if metas[i].Op == op {
					got = metas[i]
					return true
				}
			}
			return false
		}, 5*time.Second, 20*time.Millisecond, "no %s version of %s", op, k)
		return got
	}
	require.Zero(t, last(removed, store.VersionOpCreate).Proposal)

	require.NoError(t, m.DeleteRelation(ctx, removed))
	require.Equal(t, want, last(removed, store.VersionOpDelete).Proposal)
	var source []store.VersionMeta
	require.Eventually(t, func() bool {
		source, err = svc.Versions().ListVersions(context.Background(), entity.Ref{ID: "T-1"})
		return err == nil && len(source) > 0 && source[len(source)-1].Op == store.VersionOpUpdate
	}, 5*time.Second, 20*time.Millisecond, "the trigger's update of T-1 was never captured")
	update := source[len(source)-1]
	require.Equal(t, want, update.Proposal)
	require.Equal(t, "alice", update.PrincipalUser, "the trigger's update has an author")

	_, err = m.RenameEntity(ctx, "T-3", "T-30", entity.RenameOptions{})
	require.NoError(t, err)
	kept.To = "T-30"
	require.Equal(t, want, last(kept, store.VersionOpRename).Proposal)
}

func TestSQLiteAtomicSnapshot(t *testing.T) {
	t.Setenv("RELA_VERSION_SWEEP_INTERVAL", "1h")
	root := writeMinimalProject(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "metamodel.yaml"), []byte(`version: "1"
entities:
  page:
    label: Page
    id_prefix: PAGE
    faces: {draft: {}, review: {}}
    properties:
      title: {type: string}
      edition: {type: integer}
copies:
  capture:
    from: page@draft
    to: page@review
    fields: all
    guard: {permission: publish}
    snapshot: {sequence: edition}
`), 0o644))
	svc, err := discover(t, root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	ctx := principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolMCP})
	page := entity.New("", "page")
	page.SetString("title", "review me")
	created, err := svc.EntityManager().CreateEntity(ctx, page, entity.CreateOptions{Face: "draft"})
	require.NoError(t, err)
	id := created.Entity.ID
	before := 0
	req := entitymanager.CopyRequest{Definition: "capture", SourceID: id, ExpectedSequence: &before}
	for n := 1; n <= 2; n++ {
		res, err := svc.EntityManager().CopyState(ctx, req)
		require.NoError(t, err)
		require.Equal(t, n, res.Version)
		require.Equal(t, n, res.Sequence)
		_, err = svc.EntityManager().CopyState(ctx, req)
		require.ErrorIs(t, err, entitymanager.ErrSnapshotConflict)
		rows, err := svc.Versions().ListVersions(ctx, entity.Ref{ID: id, Face: "review"})
		require.NoError(t, err)
		require.Len(t, rows, n)
		before++
	}
}
