package cmdexec

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	headerCanary = "HEADER-CANARY"
	secretCanary = "SECRET-CANARY"
)

// readOnlyProject builds a project directory with a template a run may read and
// a secret it may not, and returns the root and the template directory.
func readOnlyProject(t *testing.T) (root, tmplDir string) {
	t.Helper()
	root = t.TempDir()
	tmplDir = filepath.Join(root, "templates", "pdf")
	if err := os.MkdirAll(tmplDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmplDir, "header.tex"), []byte(headerCanary), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".rela"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".rela", "secrets.yaml"), []byte(secretCanary), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, tmplDir
}

func newTestRunner(t *testing.T) *Runner {
	t.Helper()
	requireWorkingSandbox(t)
	r, err := New(20*time.Second, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRunReadOnlyReadsListedPath(t *testing.T) {
	r := newTestRunner(t)
	_, tmplDir := readOnlyProject(t)
	res, err := r.RunWith(context.Background(),
		[]string{"cat", filepath.Join(tmplDir, "header.tex")}, nil, RunSpec{ReadOnly: []string{tmplDir}})
	if err != nil {
		t.Fatalf("read of a listed path failed: %v", err)
	}
	if !strings.Contains(string(res.Output), headerCanary) {
		t.Errorf("output = %q, want the header", res.Output)
	}
}

func TestRunReadOnlyRefusesWrite(t *testing.T) {
	r := newTestRunner(t)
	_, tmplDir := readOnlyProject(t)
	header := filepath.Join(tmplDir, "header.tex")
	for _, cmd := range [][]string{
		{"sh", "-c", "echo changed > " + header},
		{"sh", "-c", "echo new > " + filepath.Join(tmplDir, "new.tex")},
	} {
		_, err := r.RunWith(context.Background(), cmd, nil, RunSpec{ReadOnly: []string{tmplDir}})
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Errorf("%v: err = %v, want the command to run and fail", cmd, err)
		}
	}
	got, err := os.ReadFile(header)
	if err != nil || string(got) != headerCanary {
		t.Errorf("header changed: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(tmplDir, "new.tex")); err == nil {
		t.Error("a file was created in a read-only path")
	}
}

func TestRunReadOnlyHidesUnlistedProjectFiles(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("read confinement is a Linux-only guarantee; see darwinSandbox docs")
	}
	r := newTestRunner(t)
	root, tmplDir := readOnlyProject(t)
	secret := filepath.Join(root, ".rela", "secrets.yaml")
	res, err := r.RunWith(context.Background(), []string{"cat", secret}, nil, RunSpec{ReadOnly: []string{tmplDir}})
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || strings.Contains(string(res.Output), secretCanary) {
		t.Errorf("read outside the listed paths: out=%q err=%v, want the command to fail", res.Output, err)
	}
}

func TestRunReadOnlyDoesNotCarryToTheNextRun(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("read confinement is a Linux-only guarantee; see darwinSandbox docs")
	}
	r := newTestRunner(t)
	_, tmplDir := readOnlyProject(t)
	header := filepath.Join(tmplDir, "header.tex")
	before := r.ExtraReadOnly()
	if _, err := r.RunWith(context.Background(), []string{"cat", header}, nil,
		RunSpec{ReadOnly: []string{tmplDir}}); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if _, err := r.RunWith(context.Background(), []string{"cat", header}, nil, RunSpec{}); err == nil {
		t.Error("a later run without the path could still read it")
	}
	if !slices.Equal(before, r.ExtraReadOnly()) {
		t.Errorf("runner read paths changed: %v -> %v", before, r.ExtraReadOnly())
	}
}

func TestRunReadOnlyRefusesBadPaths(t *testing.T) {
	r := newTestRunner(t)
	_, tmplDir := readOnlyProject(t)
	for _, p := range []string{
		"templates/pdf",
		tmplDir + "/../pdf",
		"/etc",
		"/",
		filepath.Join(tmplDir, "missing"),
	} {
		if _, err := r.RunWith(context.Background(), []string{"true"}, nil, RunSpec{ReadOnly: []string{p}}); err == nil {
			t.Errorf("read-only path %q accepted", p)
		}
	}
}

func TestWrapRefusesReadOnlyOverWritableDir(t *testing.T) {
	spec := Spec{WritableDir: "/srv/scratch/run1", ReadOnly: []string{"/srv/scratch"}}
	if err := validateSpec([]string{"true"}, spec); err == nil {
		t.Error("read-only path over the writable dir accepted")
	}
	spec.ReadOnly = []string{"relative"}
	if err := validateSpec([]string{"true"}, spec); err == nil {
		t.Error("relative read-only path accepted")
	}
}
