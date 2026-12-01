//go:build sqlite

package localproject

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/storage"
)

// A project whose config lives only in its database is recognized, opens
// without the setup prompt, and round-trips its config and data through the
// import and export actions.
func TestDatabaseProject_OpensAndRoundTrips(t *testing.T) {
	src := t.TempDir()
	writeTestFile(t, src, "schema.yaml", testSchema)
	writeTestFile(t, src, "data-entry.yaml", testDataEntry)
	writeTestFile(t, src, "entities/docs/DOC-1.md", "---\nid: DOC-1\ntype: doc\ntitle: First\n---\n")

	root := t.TempDir()
	require.False(t, IsProject(root), "an empty directory is not a project")
	fsys := storage.NewSafeFS(storage.NewOsFS())
	require.NoError(t, os.Mkdir(filepath.Join(root, project.CacheDir), 0o755))
	paths, err := project.Discover(root, fsys)
	require.NoError(t, err)
	_, err = appbuild.LoadProjectConfig(context.Background(), fsys, paths, src,
		appbuild.ConfigImportOptions{Audit: audit.Nop{}})
	require.NoError(t, err)
	require.True(t, IsProject(root), "a directory holding only rela.db is a project")

	p, err := Open(root, nil)
	require.NoError(t, err)
	require.False(t, p.NeedsSetup(), "data-entry.yaml comes from the database")
	_, err = RunDatabaseOp(context.Background(), ExportConfigOp, root, t.TempDir())
	require.ErrorIs(t, err, ErrInUse, "the open project holds the database")
	require.NoError(t, p.Close())

	ctx := context.Background()
	summary, err := RunDatabaseOp(ctx, ImportDataOp, root, src)
	require.NoError(t, err)
	assert.Contains(t, summary, "1 entities")

	out := t.TempDir()
	_, err = RunDatabaseOp(ctx, ExportConfigOp, root, out)
	require.NoError(t, err)
	_, err = RunDatabaseOp(ctx, ExportDataOp, root, out)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(out, "schema.yaml"))
	assert.FileExists(t, filepath.Join(out, "data-entry.yaml"))
	assert.FileExists(t, filepath.Join(out, "entities", "docs", "DOC-1.md"))

	_, err = RunDatabaseOp(ctx, ExportConfigOp, root, out)
	require.Error(t, err, "exporting over existing files is refused")

	_, err = RunDatabaseOp(ctx, ImportConfigOp, root, out)
	require.NoError(t, err)
	_, err = RunDatabaseOp(ctx, DatabaseOp(99), root, out)
	require.Error(t, err)
	openTest(t, root)
}

// A project whose schema lives only in its database, with no
// data-entry.yaml, can still be set up: setup reads the schema the services
// loaded, not the disk.
func TestDatabaseProject_SetupFromDatabaseSchema(t *testing.T) {
	src := t.TempDir()
	writeTestFile(t, src, "schema.yaml", testSchema)
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, project.CacheDir), 0o755))
	fsys := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover(root, fsys)
	require.NoError(t, err)
	_, err = appbuild.LoadProjectConfig(context.Background(), fsys, paths, src,
		appbuild.ConfigImportOptions{Audit: audit.Nop{}})
	require.NoError(t, err)

	p, err := Open(root, nil)
	require.NoError(t, err)
	require.True(t, p.NeedsSetup())
	assert.Equal(t, []string{"doc"}, p.Schema().EntityTypes)
	require.NoError(t, p.WriteSetup(context.Background(), "Test"))
	require.False(t, openTest(t, root).NeedsSetup())
}
