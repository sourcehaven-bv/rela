package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/output"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

func TestConfigDiffRevision(t *testing.T) {
	old := diffOldSchema
	svc, root := diffTestServices(t, &old, diffLiveMeta(map[string]metamodel.PropertyDef{"title": {Type: "string"}}))
	svc.Config = config.NewFSLoader(storage.NewOsFS(), root)
	buf := withOutput(t, output.FormatJSON)
	run := func(file string) configRevisionReport {
		t.Helper()
		buf.Reset()
		cmd := ConfigDiffCmd{Step: "host", Ref: "HEAD", File: file}
		require.NoError(t, cmd.Run(context.Background(), &svc.readServices))
		stdout := buf.String()
		var report configRevisionReport
		require.NoError(t, json.Unmarshal([]byte(stdout), &report), stdout)
		return report
	}
	same := run("")
	require.Equal(t, "HEAD", same.Ref)
	require.Equal(t, []revisionDelta{}, same.Deltas)
	require.NotNil(t, same.Changes)
	require.Empty(t, same.Changes)
	require.NoError(t, os.Mkdir(filepath.Join(root, "types"), 0700))
	included := strings.TrimPrefix(old, "version: 1\n")
	require.NoError(t, os.WriteFile(filepath.Join(root, "types", "task.yaml"), []byte(included), 0600))
	rootSchema := []byte("version: 1\nincludes: [types/task.yaml]\n")
	require.NoError(t, os.WriteFile(filepath.Join(root, "schema.yaml"), rootSchema, 0600))
	moved := run("")
	require.Empty(t, moved.Deltas)
	require.NotEmpty(t, moved.Changes)
	live := strings.Replace(old, "due: {type: string}", "due: {type: integer}", 1)
	require.NoError(t, os.WriteFile(filepath.Join(root, "schema.yaml"), []byte(live), 0600))
	got := run("")
	require.Equal(t, "needs-migration", got.Tier)
	require.Len(t, got.Deltas, 1)
	require.Equal(t, "task.due", got.Deltas[0].Subject)
	require.Len(t, got.Changes, 1)
	require.Equal(t, "entities.task.properties.due.type", got.Changes[0].Path)
	filtered := run("app.yaml")
	require.Empty(t, filtered.Changes)
	require.Equal(t, got.Deltas, filtered.Deltas)
	buf = withOutput(t, output.FormatTable)
	cmd := ConfigDiffCmd{Step: "host", Ref: "HEAD"}
	require.NoError(t, cmd.Run(context.Background(), &svc.readServices))
	require.Contains(t, buf.String(), "task.due")
	require.Contains(t, buf.String(), "needs-migration")
	cmd.Ref = "unknown-branch"
	require.ErrorContains(t, cmd.Run(context.Background(), &svc.readServices), "does not name a commit")
}

func TestConfigDiffMissingBaseline(t *testing.T) {
	svc, root := diffTestServices(t, nil, diffLiveMeta(nil))
	require.NoError(t, os.WriteFile(filepath.Join(root, "schema.yaml"), []byte(diffOldSchema), 0600))
	svc.Config = config.NewFSLoader(storage.NewOsFS(), root)
	buf := withOutput(t, output.FormatJSON)
	cmd := ConfigDiffCmd{Step: "host", Ref: "HEAD"}
	require.ErrorContains(t, cmd.Run(context.Background(), &svc.readServices), "requires schema.yaml")
	require.NotContains(t, buf.String(), "additive")
}
