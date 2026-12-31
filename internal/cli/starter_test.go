package cli

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStarterExamples(t *testing.T) {
	setBackendEnv(t)
	for _, name := range []string{"tasks", "inventory", "knowledge-base", "isms", "crm", "blank"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			env := []string{"RELA_PROJECT=" + dir}
			for _, args := range [][]string{{"init", "--template", name}, {"doctor"}, {"test", "--require-tests", "tests/starter.test.lua"}} {
				stdout, stderr, code := runCLIProcess(t, env, args...)
				require.Equal(t, 0, code, "%v: %s %s", args, stdout, stderr)
			}
			for _, file := range []string{"app.yaml", "START_HERE.md", "tests/starter.test.lua"} {
				require.FileExists(t, filepath.Join(dir, file))
			}
			for _, folder := range []string{"entities", "relations"} {
				rows, err := filepath.Glob(filepath.Join(dir, folder, "*", "*.md"))
				require.NoError(t, err)
				require.Empty(t, rows)
				rows, err = filepath.Glob(filepath.Join(dir, folder, "*.md"))
				require.NoError(t, err)
				require.Empty(t, rows)
			}
		})
	}
}
