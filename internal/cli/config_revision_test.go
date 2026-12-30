package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestConfigDiffRevision(t *testing.T) {
	old := diffOldSchema
	_, root := diffTestServices(t, &old, diffLiveMeta(map[string]metamodel.PropertyDef{"title": {Type: "string"}}))
	env := []string{"RELA_PROJECT=" + root}
	run := func(args ...string) configRevisionReport {
		t.Helper()
		cmd := []string{"config", "diff", "host", "--ref", "HEAD", "-o", "json"}
		stdout, stderr, code := runCLIProcess(t, env, append(cmd, args...)...)
		require.Equal(t, 0, code, stderr+stdout)
		var report configRevisionReport
		require.NoError(t, json.Unmarshal([]byte(stdout), &report), stdout)
		return report
	}
	same := run()
	require.Equal(t, "HEAD", same.Ref)
	require.Equal(t, []revisionDelta{}, same.Deltas)
	require.NotNil(t, same.Changes)
	require.Empty(t, same.Changes)
	require.NoError(t, os.Mkdir(filepath.Join(root, "types"), 0700))
	included := strings.TrimPrefix(old, "version: 1\n")
	require.NoError(t, os.WriteFile(filepath.Join(root, "types", "task.yaml"), []byte(included), 0600))
	rootSchema := []byte("version: 1\nincludes: [types/task.yaml]\n")
	require.NoError(t, os.WriteFile(filepath.Join(root, "schema.yaml"), rootSchema, 0600))
	moved := run()
	require.Empty(t, moved.Deltas)
	require.NotEmpty(t, moved.Changes)
	live := strings.Replace(old, "due: {type: string}", "due: {type: integer}", 1)
	require.NoError(t, os.WriteFile(filepath.Join(root, "schema.yaml"), []byte(live), 0600))
	got := run()
	require.Equal(t, "needs-migration", got.Tier)
	require.Len(t, got.Deltas, 1)
	require.Equal(t, "task.due", got.Deltas[0].Subject)
	require.Len(t, got.Changes, 1)
	require.Equal(t, "entities.task.properties.due.type", got.Changes[0].Path)
	filtered := run("--file", "app.yaml")
	require.Empty(t, filtered.Changes)
	require.Equal(t, got.Deltas, filtered.Deltas)
	stdout, stderr, code := runCLIProcess(t, env, "config", "diff", "host", "--ref", "HEAD")
	require.Equal(t, 0, code, stderr)
	require.Contains(t, stdout, "task.due")
	require.Contains(t, stdout, "needs-migration")
	_, stderr, code = runCLIProcess(t, env, "config", "diff", "host", "--ref", "unknown-branch")
	require.NotZero(t, code)
	require.Contains(t, stderr, "does not name a commit")
}

func TestConfigDiffMissingBaseline(t *testing.T) {
	_, root := diffTestServices(t, nil, diffLiveMeta(nil))
	require.NoError(t, os.WriteFile(filepath.Join(root, "schema.yaml"), []byte(diffOldSchema), 0600))
	env := []string{"RELA_PROJECT=" + root}
	stdout, stderr, code := runCLIProcess(t, env, "config", "diff", "host", "--ref", "HEAD", "-o", "json")
	require.NotZero(t, code)
	require.NotContains(t, stdout, "additive")
	require.Contains(t, stderr, "requires schema.yaml")
}
