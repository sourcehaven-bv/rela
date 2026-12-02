//go:build sqlite

package relaserver

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// databaseProject is a project whose schema.yaml and data-entry.yaml live
// only in the database's project_files table.
func databaseProject(t *testing.T) string {
	t.Helper()
	dir := diskProject(t)
	svc, err := discoverProject(&serverFlags{projectDir: dir})
	require.NoError(t, err)
	paths := svc.Paths()
	require.NoError(t, svc.Close())
	for name, body := range map[string]string{"schema.yaml": cfgSchema, "data-entry.yaml": cfgDataEntry} {
		require.NoError(t, appbuild.PutProjectConfigFile(context.Background(), paths, name, []byte(body)))
		require.NoError(t, os.Remove(filepath.Join(dir, name)))
	}
	return dir
}

func TestConfigureSQLite_WritesTheDatabase(t *testing.T) {
	dir := databaseProject(t)
	srv, id := sharedConfigServer(t, dir)

	res := renameNotes(t, srv)

	for _, name := range []string{"schema.yaml", filepath.Join("migrations", res.Migration.File)} {
		_, err := os.Stat(filepath.Join(dir, name))
		require.ErrorIs(t, err, fs.ErrNotExist, "%s stays out of the project directory", name)
	}
	cfg := srv.cur.Load().svc.Config()
	stored, err := cfg.Load(context.Background(), "schema.yaml")
	require.NoError(t, err)
	require.Contains(t, string(stored), "remarks")
	_, err = cfg.Load(context.Background(), "migrations/"+res.Migration.File)
	require.NoError(t, err)

	e, err := srv.cur.Load().svc.Store().GetEntity(context.Background(), entity.Ref{ID: id})
	require.NoError(t, err)
	require.Equal(t, "hello", e.Properties["remarks"])
}

func TestConfigureSQLite_DiskFileStaysOnDisk(t *testing.T) {
	dir := diskProject(t)
	srv, _ := sharedConfigServer(t, dir)
	renameNotes(t, srv)
	onDisk, err := os.ReadFile(filepath.Join(dir, "schema.yaml"))
	require.NoError(t, err)
	require.Contains(t, string(onDisk), "remarks")
}
