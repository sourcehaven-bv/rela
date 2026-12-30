package cli

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/datamigration"
	"github.com/Sourcehaven-BV/rela/internal/output"
)

func TestMigrateStatusDataOnly(t *testing.T) {
	meta := migrateTestMeta()
	svc, root := migrateTestServices(t, meta)
	baselineEmpty(t, svc)
	const name = "20260919143022-backfill-owner.yaml"
	writeMigration(t, root, name, meta, "  - set_default: {entity: task, property: owner, value: private-default}\n")
	buf := withOutput(t, output.FormatJSON)
	for _, strict := range []bool{false, true} {
		buf.Reset()
		err := (&MigrateStatusCmd{CheckPending: strict}).Run(t.Context(), svc)
		if strict {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}
		var report migrationPreflight
		require.NoError(t, json.Unmarshal(buf.Bytes(), &report))
		require.Equal(t, datamigration.StatusInSync, report.Status)
		require.False(t, report.Ready)
		require.Equal(t, []string{name}, report.Pending)
		require.NotContains(t, buf.String(), "private-default")
		require.Empty(t, readApplied(t, svc).AppliedNames())
	}
	require.NoError(t, (&MigrateDataCmd{Apply: true}).Run(t.Context(), svc))
	buf.Reset()
	require.NoError(t, (&MigrateStatusCmd{CheckPending: true}).Run(t.Context(), svc))
	var report migrationPreflight
	require.NoError(t, json.Unmarshal(buf.Bytes(), &report))
	require.True(t, report.Ready)
	require.Equal(t, 1, report.Files)
	require.Equal(t, []string{}, report.Pending)
}

func TestMigrateStatusJSONCLI(t *testing.T) {
	setBackendEnv(t)
	env := []string{"RELA_PROJECT=" + t.TempDir()}
	_, stderr, code := runCLIProcess(t, env, "init", "--template", "tasks")
	require.Zero(t, code, stderr)
	stdout, stderr, code := runCLIProcess(t, env, "migrate", "status", "-o", "json", "--check-pending")
	require.Zero(t, code, stderr)
	var report migrationPreflight
	require.NoError(t, json.Unmarshal([]byte(stdout), &report), stdout)
	require.True(t, report.Ready)
	require.Equal(t, []string{}, report.Pending)
}

func TestMigrateStatusUnbaselinedJSON(t *testing.T) {
	meta := migrateTestMeta()
	svc, root := migrateTestServices(t, meta)
	writeMigration(t, root, "20260919143022-backfill-owner.yaml", meta, "  - set_default: {entity: task, property: owner, value: none}\n")
	buf := withOutput(t, output.FormatJSON)
	require.Error(t, (&MigrateStatusCmd{}).Run(t.Context(), svc))
	var report migrationPreflight
	require.NoError(t, json.Unmarshal(buf.Bytes(), &report))
	require.Equal(t, datamigration.StatusUnbaselined, report.Status)
	require.False(t, report.Ready)
	require.Nil(t, readApplied(t, svc))
}
