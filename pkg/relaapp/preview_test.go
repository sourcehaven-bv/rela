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

	schema := []byte(`attachments: {scan_cmd: global, other: discard}
properties:
  file: {type: file, scan_cmd: local}
  files: [{scan_cmd: nested, label: Keep}]
`)
	got, err = PreviewYAML("schema.yaml", schema)
	require.NoError(t, err)
	require.YAMLEq(t, "properties: {file: {type: file}, files: [{label: Keep}]}", string(got))

	for _, name := range []string{"schema.yaml", "app.yaml", "parts/types.yaml"} {
		got, err = PreviewYAML(name, []byte("spaces: [{1: value, nested: {command: run, script: run.lua, lua: code}}]"))
		require.ErrorContains(t, err, "mapping keys")
		require.Nil(t, got)
	}

	files := map[string][]byte{"preview.json": []byte("{}"), "app.yaml": []byte("{}\n")}
	files["schema.yaml"] = []byte("properties:\n    file:\n        scan_cmd: local\n")
	require.Error(t, checkPreview(files))
	files["schema.yaml"] = []byte("properties:\n    file:\n        type: file\n")
	require.NoError(t, checkPreview(files))

	_, err = PreviewIncludes([]byte("includes: [../outside.yaml]"))
	require.Error(t, err)
	_, err = PreviewIncludes([]byte("includes: [spaces/project.yaml]"))
	require.NoError(t, err)
}
