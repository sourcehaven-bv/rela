package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
				require.Empty(t, check.Hint)
				require.Empty(t, check.BlockedBy)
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
	for _, file := range []string{"flows", "acl", "schema"} {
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
				require.Contains(t, check.Hint, file+".yaml")
			}
		}
		require.True(t, found)
		stdout, stderr, code = runCLIProcess(t, env, "doctor", "--quiet")
		require.Equal(t, 1, code, stderr)
		require.Contains(t, stdout, "Check ")
		require.Contains(t, stdout, file+".yaml")
		require.NotContains(t, stdout, "skipped")
		if file == "schema" {
			stdout, stderr, code = runCLIProcess(t, env, "doctor")
			require.Equal(t, 1, code, stderr)
			require.Contains(t, stdout, "Fix schema first and rerun rela doctor.")
		}
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, "broken: [", string(data))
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
	require.Contains(t, configurationHealth(t.Context(), report), healthCheck{Name: "subscriptions", Status: "skipped", BlockedBy: "schedules"})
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

func TestDoctorWorkflows(t *testing.T) {
	root := seedProject(t)
	check := func() healthCheck {
		t.Helper()
		report, err := projectsetup.Validate(t.Context(), root)
		require.NoError(t, err)
		for _, c := range configurationHealth(t.Context(), report) {
			if c.Name == "flows" {
				return c
			}
		}
		t.Fatal("missing flows check")
		return healthCheck{}
	}
	require.Equal(t, "skipped", check().Status)
	writeProjectFile(t, root, "flows.yaml", cliFlowsYAML)
	valid := check()
	require.Equal(t, "ok", valid.Status)
	require.Contains(t, valid.Detail, "flows.review.start")
	bad := "triggers:\n  bad:\n    on: {entity: item, created: true, when: \"entity.nope == 1\"}\n" +
		"    outputs:\n      - set: {properties: {title: stamped}}\n"
	writeProjectFile(t, root, "flows.yaml", bad)
	result := check()
	require.Equal(t, "error", result.Status)
	require.Contains(t, result.Detail, "bad")
	schema, err := os.ReadFile(filepath.Join(root, "metamodel.yaml"))
	require.NoError(t, err)
	writeProjectFile(t, root, "metamodel.yaml", strings.Replace(string(schema), "ITEM-", "RUN-", 1))
	writeProjectFile(t, root, "flows.yaml", strings.Replace(bad, "entity.nope == 1", "entity.title == 'done'", 1))
	require.Equal(t, "ok", check().Status)
	writeProjectFile(t, root, "flows.yaml", cliFlowsYAML)
	require.Contains(t, check().Detail, "id prefix")
	writeProjectFile(t, root, "flows.yaml", bad)
	writeProjectFile(t, root, "acl.yaml", "broken: [")
	require.Equal(t, healthCheck{Name: "flows", Status: "skipped", BlockedBy: "acl"}, check())
	require.NoError(t, os.Remove(filepath.Join(root, "flows.yaml")))
	require.Equal(t, healthCheck{Name: "flows", Status: "skipped"}, check())
}

func TestDoctorHookWarning(t *testing.T) {
	root := seedProject(t)
	writeProjectFile(t, root, "metamodel.yaml", `entities:
  item:
    label: Item
    id_type: sequential
    id_prefix: ITEM-
    properties:
      title: {type: string}
      status: {type: string}
`)
	require.NoError(t, os.Mkdir(filepath.Join(root, "scripts"), 0700))
	writeProjectFile(t, root, "scripts/item.lua", `entity.status = "open"`)
	writeProjectFile(t, root, "acl.yaml", "roles:\n  clerk:\n    fields:\n      item: [{field: title}]\n")
	writeProjectFile(t, root, "flows.yaml", "hooks:\n  item: {script: scripts/item.lua}\n")
	report, err := projectsetup.Validate(t.Context(), root)
	require.NoError(t, err)
	for _, c := range configurationHealth(t.Context(), report) {
		if c.Name == "flows" {
			require.Equal(t, "ok", c.Status, c)
			require.Contains(t, c.Detail, "clerk")
			return
		}
	}
	t.Fatal("missing flows check")
}

func TestDoctorIndependentScheduledChecks(t *testing.T) {
	dir := t.TempDir()
	_, err := projectsetup.InitializeStarter(dir, "tasks")
	require.NoError(t, err)
	writeProjectFile(t, dir, "mail-templates.yaml", "broken: [")
	writeProjectFile(t, dir, "subscriptions.yaml", "subscriptions: {}")
	writeProjectFile(t, dir, "schedules.yaml", "tasks: []")
	report, err := projectsetup.Validate(t.Context(), dir)
	require.NoError(t, err)
	require.Error(t, report.MailTemplatesError)
	checks := configurationHealth(t.Context(), report)
	for _, name := range []string{"schedules", "subscriptions"} {
		require.Contains(t, checks, healthCheck{Name: name, Status: "ok"})
	}
	writeProjectFile(t, dir, "schedules.yaml", "tasks:\n  - name: digest\n    template: missing\n    every: day\n    for_each: {entity_type: task}\n")
	report, err = projectsetup.Validate(t.Context(), dir)
	require.NoError(t, err)
	require.ErrorContains(t, report.SchedulesError, "unknown mail template")
	require.Contains(t, configurationHealth(t.Context(), report), healthCheck{Name: "subscriptions", Status: "ok"})
}
