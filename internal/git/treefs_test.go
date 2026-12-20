package git

import (
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

func commitFile(t *testing.T, repo *gogit.Repository, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add(filepath.ToSlash(rel)); err != nil {
		t.Fatal(err)
	}
	sig := &object.Signature{Name: "t", Email: "t@example.invalid", When: time.Now()}
	if _, err := wt.Commit("c", &gogit.CommitOptions{Author: sig}); err != nil {
		t.Fatal(err)
	}
}

func TestTreeFS(t *testing.T) {
	root := t.TempDir()
	repo, err := gogit.PlainInit(root, false)
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, root, "proj/schema.yaml", "v1")
	commitFile(t, repo, root, "proj/schema.yaml", "v2")
	if err := os.WriteFile(filepath.Join(root, "proj", "schema.yaml"), []byte("dirty"), 0o644); err != nil {
		t.Fatal(err)
	}
	schema := filepath.Join(root, "proj", "schema.yaml")

	tests := []struct {
		name, ref, path, want string
		notExist, openErr     bool
	}{
		{name: "head", ref: "HEAD", path: schema, want: "v2"},
		{name: "parent", ref: "HEAD~1", path: schema, want: "v1"},
		{name: "missing file", ref: "HEAD", path: filepath.Join(root, "proj", "nope.yaml"), notExist: true},
		{name: "outside worktree", ref: "HEAD", path: filepath.Join(filepath.Dir(root), "x.yaml"), notExist: true},
		{name: "bad ref", ref: "no-such-branch", openErr: true},
		{name: "empty ref", ref: "", openErr: true},
		{name: "option-like ref", ref: "--output=/tmp/x", openErr: true},
		{name: "space in ref", ref: "HEAD foo", openErr: true},
		{name: "colon path ref", ref: "HEAD:secret", openErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tfs, err := OpenTreeFS(t.Context(), filepath.Join(root, "proj"), tc.ref, os.Environ())
			if tc.openErr {
				if err == nil {
					t.Fatal("want open error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := tfs.ReadFile(tc.path)
			if tc.notExist {
				if !errors.Is(err, iofs.ErrNotExist) {
					t.Fatalf("want ErrNotExist, got %v", err)
				}
				return
			}
			if err != nil || string(got) != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
			if fi, err := tfs.Stat(tc.path); err != nil || fi.Size() != int64(len(tc.want)) {
				t.Fatalf("stat: %v %v", fi, err)
			}
		})
	}

	t.Run("writes refused", func(t *testing.T) {
		tfs, err := OpenTreeFS(t.Context(), root, "HEAD", os.Environ())
		if err != nil {
			t.Fatal(err)
		}
		if err := tfs.WriteFile(schema, nil, 0o644); !errors.Is(err, storage.ErrReadOnly) {
			t.Fatalf("want ErrReadOnly, got %v", err)
		}
		if b, _ := os.ReadFile(schema); string(b) != "dirty" {
			t.Fatal("worktree changed")
		}
	})

	t.Run("not a repo", func(t *testing.T) {
		if _, err := OpenTreeFS(t.Context(), t.TempDir(), "HEAD", os.Environ()); err == nil {
			t.Fatal("want error")
		}
	})
}
