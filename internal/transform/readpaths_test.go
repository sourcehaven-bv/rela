package transform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

const (
	headerCanary = "HEADER-CANARY"
	secretCanary = "SECRET-CANARY"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// projectWithTemplate builds a project holding a PDF header a transform may
// read and data it may not.
func projectWithTemplate(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "templates", "pdf", "header.tex"), headerCanary)
	writeFile(t, filepath.Join(root, ".rela", "secrets.yaml"), secretCanary)
	writeFile(t, filepath.Join(root, "entities", "task", "TASK-1.md"), secretCanary)
	return root
}

func runProjectTransform(t *testing.T, root string, command ...string) (Result, error) {
	t.Helper()
	reg := Registry{"t": {From: FormatMarkdown, Command: command, Produces: "text/plain", Read: []string{"templates/pdf"}}}
	return NewEngine().Run(context.Background(), root, reg, "t", RendererFunc(func(context.Context) ([]byte, error) {
		return []byte("BODY"), nil
	}))
}

func TestEngine_Run_ReadsListedProjectFile(t *testing.T) {
	skipOnWindows(t)
	root := projectWithTemplate(t)
	res, err := runProjectTransform(t, root, "cat", "{project}/templates/pdf/header.tex", "{in}")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if string(res.Data) != headerCanary+"BODY" {
		t.Errorf("data = %q", res.Data)
	}
}

func TestEngine_Run_CannotReadOutsideListedPaths(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("read confinement is a Linux-only guarantee; see cmdexec darwinSandbox docs")
	}
	root := projectWithTemplate(t)
	if err := os.Symlink("../../.rela/secrets.yaml", filepath.Join(root, "templates", "pdf", "link")); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{
		"{project}/.rela/secrets.yaml",
		"{project}/entities/task/TASK-1.md",
		"{project}/templates/pdf/link",
	} {
		res, err := runProjectTransform(t, root, "cat", target)
		requireCommandFailed(t, err)
		if strings.Contains(string(res.Data), secretCanary) {
			t.Errorf("read of %s leaked the secret: %q", target, res.Data)
		}
	}
}

// requireCommandFailed asserts that the command itself ran and exited
// non-zero, so a pre-flight refusal cannot pass for a sandbox denial.
func requireCommandFailed(t *testing.T, err error) {
	t.Helper()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("err = %v, want the command to run and fail", err)
	}
}

func TestEngine_Run_RefusesPlaceholderWithoutReadPaths(t *testing.T) {
	reg := Registry{"t": {From: FormatMarkdown, Command: []string{"cat", "{project}/x"}, Produces: "text/plain"}}
	_, err := NewEngine().Run(context.Background(), t.TempDir(), reg, "t", RendererFunc(func(context.Context) ([]byte, error) {
		return nil, nil
	}))
	if err == nil || !strings.Contains(err.Error(), "lists no read path") {
		t.Fatalf("err = %v", err)
	}
}

func TestEngine_Run_CannotWriteListedPaths(t *testing.T) {
	skipOnWindows(t)
	root := projectWithTemplate(t)
	header := filepath.Join(root, "templates", "pdf", "header.tex")
	_, err := runProjectTransform(t, root, "sh", "-c", "echo changed > {project}/templates/pdf/header.tex")
	requireCommandFailed(t, err)
	if got, err := os.ReadFile(header); err != nil || string(got) != headerCanary {
		t.Errorf("header changed: %q, %v", got, err)
	}
}

func TestResolveReadPaths(t *testing.T) {
	skipOnWindows(t)
	tests := []struct {
		name    string
		setup   func(t *testing.T, root string)
		read    []string
		wantErr string
	}{
		{name: "directory", read: []string{"templates/pdf"}},
		{name: "single file", read: []string{"templates/pdf/header.tex"}},
		{
			name: "symlink inside a listed directory",
			setup: func(t *testing.T, root string) {
				t.Helper()
				if err := os.Symlink("../../.rela/secrets.yaml", filepath.Join(root, "templates", "pdf", "s")); err != nil {
					t.Fatal(err)
				}
			},
			read: []string{"templates/pdf"},
		},
		{name: "missing", read: []string{"templates/none"}, wantErr: "no such file"},
		{name: "outside templates", read: []string{"entities"}, wantErr: "templates/"},
		{
			name: "symlinked directory",
			setup: func(t *testing.T, root string) {
				t.Helper()
				if err := os.Symlink(filepath.Join(root, ".rela"), filepath.Join(root, "templates", "link")); err != nil {
					t.Fatal(err)
				}
			},
			read:    []string{"templates/link"},
			wantErr: "passes through a symlink",
		},
		{
			name: "dot-named descendant",
			setup: func(t *testing.T, root string) {
				t.Helper()
				writeFile(t, filepath.Join(root, "templates", "pdf", "sub", ".env"), "x")
			},
			read:    []string{"templates/pdf"},
			wantErr: "starts with",
		},
		{
			name: "nested project",
			setup: func(t *testing.T, root string) {
				t.Helper()
				writeFile(t, filepath.Join(root, "templates", "pdf", "p", "schema.yaml"), "x")
			},
			read:    []string{"templates/pdf"},
			wantErr: "nested project",
		},
		{
			name: "inside a nested project",
			setup: func(t *testing.T, root string) {
				t.Helper()
				writeFile(t, filepath.Join(root, "templates", "proj", "schema.yaml"), "x")
				writeFile(t, filepath.Join(root, "templates", "proj", "entities", "a.md"), "x")
			},
			read:    []string{"templates/proj/entities"},
			wantErr: "nested project",
		},
		{
			name: "templates is itself a project",
			setup: func(t *testing.T, root string) {
				t.Helper()
				writeFile(t, filepath.Join(root, "templates", "schema.yaml"), "x")
			},
			read:    []string{"templates/pdf"},
			wantErr: "nested project",
		},
		{
			name: "too many entries",
			setup: func(t *testing.T, root string) {
				t.Helper()
				dir := filepath.Join(root, "templates", "big")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				for i := range maxReadEntries {
					if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(i)), nil, 0o644); err != nil {
						t.Fatal(err)
					}
				}
			},
			read:    []string{"templates/big"},
			wantErr: "more than",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := projectWithTemplate(t)
			if tc.setup != nil {
				tc.setup(t, root)
			}
			resolvedRoot, paths, err := ResolveReadPaths(root, tc.read)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want, _ := filepath.EvalSymlinks(root)
			if resolvedRoot != want || len(paths) != 1 || paths[0] != filepath.Join(want, tc.read[0]) {
				t.Errorf("got %q %v", resolvedRoot, paths)
			}
		})
	}
}

func TestResolveReadPathsNeedsARoot(t *testing.T) {
	if _, _, err := ResolveReadPaths("", []string{"templates/pdf"}); err == nil {
		t.Error("empty project root accepted")
	}
}
