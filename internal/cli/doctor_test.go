package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
)

func TestDoctorStarters(t *testing.T) {
	for _, name := range []string{"architecture", "tasks", "crm", "inventory", "knowledge-base", "isms", "blank"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			result, err := projectsetup.InitializeStarter(dir, name)
			require.NoError(t, err)
			report, err := projectsetup.Validate(t.Context(), result.Root)
			require.NoError(t, err)
			for _, check := range configurationHealth(t.Context(), report) {
				require.NotEqual(t, "error", check.Status, check)
			}
			_, err = projectsetup.InitializeStarter(dir, "tasks")
			require.ErrorContains(t, err, "already initialized")
		})
	}
	dir := t.TempDir()
	_, err := projectsetup.InitializeStarter(dir, "../tasks")
	require.ErrorContains(t, err, "unknown starter")
	require.NoFileExists(t, filepath.Join(dir, "schema.yaml"))
}

func TestDoctorCLI(t *testing.T) {
	dir := t.TempDir()
	env := []string{"RELA_PROJECT=" + dir}
	stdout, stderr, code := runCLIProcess(t, env, "init", "--template", "tasks")
	require.Equal(t, 0, code, stderr)
	require.Contains(t, stdout, "rela create task")
	stdout, stderr, code = runCLIProcess(t, env, "doctor")
	require.Equal(t, 0, code, stderr)
	require.Contains(t, stdout, "schema")
	for _, file := range []string{"acl", "schema"} {
		path := filepath.Join(dir, file+".yaml")
		require.NoError(t, os.WriteFile(path, []byte("broken: ["), 0600))
		stdout, stderr, code = runCLIProcess(t, env, "doctor", "--output", "json")
		require.Equal(t, 1, code, stderr)
		var checks []healthCheck
		require.NoError(t, json.Unmarshal([]byte(stdout), &checks), stdout)
		var found bool
		for _, check := range checks {
			if check.Name == file {
				found = true
				require.Equal(t, "error", check.Status)
				require.NotEmpty(t, check.Detail)
			}
		}
		require.True(t, found)
		require.NoError(t, os.Remove(path))
	}
}

func TestDoctorBlockedSubscriptions(t *testing.T) {
	dir := t.TempDir()
	_, err := projectsetup.InitializeStarter(dir, "tasks")
	require.NoError(t, err)
	for _, file := range []string{"schedules.yaml", "subscriptions.yaml"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte("broken: ["), 0600))
	}
	report, err := projectsetup.Validate(t.Context(), dir)
	require.NoError(t, err)
	require.Error(t, report.SchedulesError)
	require.Contains(t, configurationHealth(t.Context(), report), healthCheck{Name: "subscriptions", Status: "skipped"})
}

func TestTasksQuickStart(t *testing.T) {
	setBackendEnv(t)
	env := []string{"RELA_PROJECT=" + t.TempDir()}
	for _, args := range [][]string{
		{"init", "--template", "tasks"},
		{"create", "project", "-P", "name=Website relaunch"},
		{"create", "task", "-P", "title=Build the landing page"},
		{"link", "TASK-001", "belongs-to", "PROJ-001"},
		{"show", "TASK-001"},
		{"trace", "path", "TASK-001", "PROJ-001"},
	} {
		stdout, stderr, code := runCLIProcess(t, env, args...)
		require.Equal(t, 0, code, "%v: %s %s", args, stdout, stderr)
	}
}
