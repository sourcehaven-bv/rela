package reladocs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
)

func TestReladocsMain_BuildsManual(t *testing.T) {
	project, err := filepath.Abs("../../prototypes/data-entry/project")
	if err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(filepath.Join(project, "schema.yaml")); statErr != nil {
		t.Skip("prototype project not found")
	}
	dir := t.TempDir()
	manual := filepath.Join(dir, "manual.md")
	out := filepath.Join(dir, "out.md")
	if writeErr := os.WriteFile(manual, []byte("# Manual\n\nPlain text.\n"), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	t.Setenv("RELA_DATABASE_URL", "")
	for k, v := range backendtest.Env(t) {
		t.Setenv(k, v)
	}
	code := Main(context.Background(),
		[]string{"rela-docs", "--project", project, "build", manual, "--out", out},
		WithVersion("test"))
	if code != 0 {
		t.Fatalf("Main = %d, want 0", code)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "Plain text.") {
		t.Errorf("output lost the manual text: %q", got)
	}
}

func TestReladocsMain_NoProjectFails(t *testing.T) {
	t.Setenv("RELA_DATABASE_URL", "")
	code := Main(context.Background(),
		[]string{"rela-docs", "--project", t.TempDir(), "build", "missing.md"})
	if code == 0 {
		t.Fatal("Main succeeded outside a project")
	}
}
