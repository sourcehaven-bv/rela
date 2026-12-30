//go:build !postgres && !memorybackend

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
)

func TestPlaygroundIsolated(t *testing.T) {
	parent := t.TempDir()
	_, err := projectsetup.InitializeStarter(parent, "tasks")
	require.NoError(t, err)
	temp := filepath.Join(parent, "scratch")
	require.NoError(t, os.Mkdir(temp, 0700))
	env := []string{"RELA_PROJECT=" + parent, "TMPDIR=" + temp, "TMP=" + temp, "TEMP=" + temp, "RELA_DATABASE_URL=invalid"}
	for _, template := range []string{"tasks", "crm", "inventory", "knowledge-base", "isms", "blank"} {
		t.Run(template, func(t *testing.T) {
			stdout, stderr, code := runCLIProcess(t, env, "playground", "--template", template, "-o", "json")
			require.Equal(t, 0, code, stderr)
			var got playgroundResult
			require.NoError(t, json.Unmarshal([]byte(stdout), &got), stdout)
			require.Equal(t, temp, filepath.Dir(got.Root))
			require.NotEmpty(t, got.Records)
			require.FileExists(t, filepath.Join(got.Root, "app.yaml"))
			guide, readErr := os.ReadFile(filepath.Join(got.Root, "START_HERE.md"))
			require.NoError(t, readErr)
			require.Contains(t, string(guide), "rela --project=. list")
			require.NotContains(t, string(guide), "rela create")
			projectEnv := []string{"RELA_PROJECT=" + got.Root}
			if template == "blank" {
				require.Len(t, got.Records, 1)
				stdout, stderr, code = runCLIProcess(t, projectEnv, "show", got.Records[0])
				require.Equal(t, 0, code, stderr)
				require.Contains(t, stdout, "First item")
				return
			}
			require.Len(t, got.Records, 2)
			stdout, stderr, code = runCLIProcess(t, projectEnv, "trace", "path", got.Records[0], got.Records[1])
			require.Equal(t, 0, code, stderr)
			require.Contains(t, stdout, got.Records[1])
		})
	}
	entries, err := os.ReadDir(filepath.Join(parent, "entities"))
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestPlaygroundRefusesTenant(t *testing.T) {
	dir := t.TempDir()
	_, stderr, code := runCLIProcess(t, []string{"TMPDIR=" + dir, "RELA_TENANT_MODE=1"}, "playground")
	require.NotZero(t, code)
	require.Contains(t, stderr, "tenant")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, entries)
}
