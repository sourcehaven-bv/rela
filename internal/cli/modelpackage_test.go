package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelPackageCLI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "crm")
	_, stderr, code := runCLIProcess(t, nil, "package", "new", "crm", dir)
	require.Zerof(t, code, "%s", stderr)
	stdout, stderr, code := runCLIProcess(t, nil, "package", "inspect", dir, "-o", "json")
	require.Zerof(t, code, "%s", stderr)
	require.Contains(t, stdout, "crm.item")
}

func TestModelPackageOutput(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "example")
	_, stderr, code := runCLIProcess(t, nil, "package", "new", "crm", dir)
	require.Zerof(t, code, "%s", stderr)
	f, err := os.OpenFile(filepath.Join(dir, "schema.yaml"), os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)
	_, err = f.WriteString("types:\n  \"safe\\nforged\": {values: [one, two]}\n")
	require.NoError(t, err)
	require.NoError(t, f.Close())
	stdout, stderr, code := runCLIProcess(t, nil, "package", "inspect", dir)
	require.Zerof(t, code, "%s", stderr)
	require.Contains(t, stdout, "safe�forged")
}

func TestModelPackageInstallCLI(t *testing.T) {
	dir := t.TempDir()
	env := []string{"RELA_PROJECT=" + dir}
	pkg := filepath.Join(t.TempDir(), "model")
	for _, args := range [][]string{{"init", "--template", "blank"}, {"package", "new", "crm", pkg}} {
		_, stderr, code := runCLIProcess(t, env, args...)
		require.Zero(t, code, stderr)
	}
	stdout, stderr, code := runCLIProcess(t, env, "package", "install", pkg, "-o", "json")
	require.Zero(t, code, stderr)
	var plan struct{ Approval string }
	require.NoError(t, json.Unmarshal([]byte(stdout), &plan))
	require.Len(t, plan.Approval, 64)
	stdout, stderr, code = runCLIProcess(t, env, "package", "install", pkg, "--apply="+plan.Approval)
	require.Zero(t, code, stderr)
	require.Contains(t, stdout, "Installed")
	stdout, stderr, code = runCLIProcess(t, env, "doctor")
	require.Zero(t, code, stdout+stderr)
}
