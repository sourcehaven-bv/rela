//go:build sqlite

package appbuild_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/datamigration"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

const renameBeforeMetamodel = `version: "1.0"
entities:
  task:
    label: Task
    plural: tasks
    id_prefix: "TSK-"
    id_type: sequential
    properties:
      title: {type: string}
`

const renameAfterMetamodel = `version: "1.0"
entities:
  ops_task:
    label: Task
    plural: tasks
    id_prefix: "TSK-"
    id_type: sequential
    properties:
      title: {type: string}
`

const renamePolicy = `roles:
  admin:
    read: ["*"]
    create: ["*"]
    update: ["*"]
assignments:
  alice: admin
`

// TestSQLiteLuaHistoryAfterTypeRename is BUG-TJ6DFCO end to end: after a
// rename_entity_type migration, a scheduled script reads the full history of
// an affected entity. The version written before the rename keeps its old
// type and is marked as written under another schema.
func TestSQLiteLuaHistoryAfterTypeRename(t *testing.T) {
	t.Setenv("RELA_VERSION_SWEEP_INTERVAL", "20ms")
	t.Setenv("RELA_VERSION_SWEEP_IDLE", "1ms")
	open := discoverer(t)

	root := t.TempDir()
	writeMetamodelBody(t, root, renameBeforeMetamodel)
	writePolicy(t, root, renamePolicy)
	before, err := open(root)
	require.NoError(t, err)
	alice := boundAs(t, before, principal.Principal{User: "alice", Tool: principal.ToolScheduler})
	e := entity.New("", "task")
	e.SetString("title", "first")
	created, err := before.EntityManager().CreateEntity(alice, e, entity.CreateOptions{})
	require.NoError(t, err)
	id := created.Entity.ID
	waitForVersions(t, before.Versions().ListVersions, id, 1)
	baseline, err := datamigration.NewState(metamodel.NewShapeProjection(before.Meta()), nil, time.Now())
	require.NoError(t, err)
	require.NoError(t, before.MigState().Save(alice, baseline))
	oldMeta := before.Meta()
	require.NoError(t, before.Close())

	writeMetamodelBody(t, root, renameAfterMetamodel)
	after, err := open(root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = after.Close() })
	writeRenameMigration(t, root, oldMeta, after.Meta())
	runMigrations(t, root, after)
	waitForVersions(t, after.Versions().ListVersions, id, 2)

	ctx := boundAs(t, after, principal.Principal{User: "alice", Tool: principal.ToolScheduler})
	var out strings.Builder
	rt := lua.NewWriter(after.Scheduler().ScheduledLuaWriteDeps(), &out,
		lua.WithContext(ctx), lua.WithPrincipal(principal.From(ctx)))
	defer rt.Close()
	require.NoError(t, rt.RunString(`
for _, row in ipairs(rela.history("`+id+`")) do
  local v = rela.get_version("`+id+`", row.version)
  rela.output(v.version .. " type=" .. v.type .. " title=" .. tostring(v.properties.title) ..
    " current=" .. tostring(v.current_schema))
end
`))
	got := out.String()
	for _, want := range []string{
		"1 type=task title=first current=false",
		"2 type=ops_task title=first current=true",
	} {
		require.Contains(t, got, want)
	}
}

func writeRenameMigration(t *testing.T, root string, from, to *metamodel.Metamodel) {
	t.Helper()
	fromJSON, err := metamodel.NewShapeProjection(from).JSON()
	require.NoError(t, err)
	toJSON, err := metamodel.NewShapeProjection(to).JSON()
	require.NoError(t, err)
	dir := filepath.Join(root, datamigration.MigrationsDir)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	body := "description: rename task\nsteps:\n" +
		"  - rename_entity_type: {from: task, to: ops_task}\n" +
		"from_projection: " + string(fromJSON) + "\n" +
		"to_projection: " + string(toJSON) + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "20261128120000-rename-task.yaml"), []byte(body), 0o600))
}

// runMigrations applies the pending migrations of root to svc's store, as
// `rela migrate data --apply` does.
func runMigrations(t *testing.T, root string, svc *appbuild.Services) {
	t.Helper()
	ctx := t.Context()
	files, err := datamigration.LoadDir(os.DirFS(root))
	require.NoError(t, err)
	state, err := svc.MigState().Load(ctx)
	require.NoError(t, err)
	stored, err := state.ShapeProjection()
	require.NoError(t, err)
	plan, err := datamigration.Resolve(stored, state.AppliedNames(), metamodel.NewShapeProjection(svc.Meta()), files)
	require.NoError(t, err)
	require.Len(t, plan, 1)
	runner, err := datamigration.NewRunner(datamigration.Deps{
		Store:    svc.Store(),
		Meta:     svc.Meta(),
		State:    svc.State(),
		MigState: svc.MigState(),
		Audit:    svc.Audit(),
		ScriptFS: os.DirFS(root),
		Versions: svc.Versions(),
		Lock:     datamigration.LockFor(svc.Store(), filepath.Join(root, ".rela")),
	})
	require.NoError(t, err)
	_, err = runner.Run(ctx, plan, true)
	require.NoError(t, err)
}
