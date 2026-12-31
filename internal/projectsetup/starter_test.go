package projectsetup_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
)

func TestStarterPreservesFiles(t *testing.T) {
	for _, name := range []string{"app.yaml", "START_HERE.md", "tests/starter.test.lua"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, name)
			require.NoError(t, os.MkdirAll(filepath.Dir(file), 0755))
			require.NoError(t, os.WriteFile(file, []byte("existing"), 0644))
			_, err := projectsetup.InitializeStarter(dir, "tasks")
			require.ErrorIs(t, err, os.ErrExist)
			data, err := os.ReadFile(file)
			require.NoError(t, err)
			require.Equal(t, "existing", string(data))
			require.NoFileExists(t, filepath.Join(dir, "schema.yaml"))
			require.NoError(t, os.Remove(file))
			_, err = projectsetup.InitializeStarter(dir, "tasks")
			require.NoError(t, err)
		})
	}
}

func TestStarterRefusesLinkedTests(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "tests")); err != nil {
		t.Skip(err)
	}
	_, err := projectsetup.InitializeStarter(dir, "tasks")
	require.ErrorContains(t, err, "tests must be a directory")
	require.NoFileExists(t, filepath.Join(outside, "starter.test.lua"))
	require.NoFileExists(t, filepath.Join(dir, "schema.yaml"))
}

func TestStarterPreservesLegacyApp(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "data-entry.yaml"), []byte("existing"), 0644))
	_, err := projectsetup.InitializeStarter(dir, "tasks")
	require.ErrorContains(t, err, "data-entry.yaml")
	require.NoFileExists(t, filepath.Join(dir, "app.yaml"))
	require.NoFileExists(t, filepath.Join(dir, "schema.yaml"))
}
