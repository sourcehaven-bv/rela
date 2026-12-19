package relaapp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInspectFolder(t *testing.T) {
	dir := t.TempDir()
	const app = "app: {name: Example}"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "schema.yaml"), []byte("{}"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "app.yaml"), []byte(app), 0o600))
	info, err := InspectProject(t.Context(), dir)
	require.NoError(t, err)
	require.Equal(t, app, string(info.App))
	require.Nil(t, info.Preview)
}

func TestPreviewConfig(t *testing.T) {
	raw := []byte("app: {name: Demo}\ncommands: {run: {script: run.lua}}\nspaces: [{items: [{action: push}, {list: safe}]}]\nwebhooks: {secret: token}\n")
	got, err := PreviewYAML("app.yaml", raw)
	require.NoError(t, err)
	require.Contains(t, string(got), "list: safe")
	require.NotContains(t, string(got), "push")
	require.NotContains(t, string(got), "run.lua")
	require.NotContains(t, string(got), "secret")
	_, err = PreviewIncludes([]byte("includes: [../outside.yaml]"))
	require.Error(t, err)
	_, err = PreviewIncludes([]byte("includes: [spaces/project.yaml]"))
	require.NoError(t, err)
}
