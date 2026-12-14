package rootfs_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/rootfs"
)

func TestDirRefusesRenamedFile(t *testing.T) {
	root := t.TempDir()
	load := func() error {
		_, err := rootfs.New(root).Load(t.Context(), "app.yaml")
		return err
	}
	if err := load(); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("no file: err = %v, want not-exist", err)
	}
	if err := os.WriteFile(filepath.Join(root, "data-entry.yaml"), []byte("x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := load(); !errors.Is(err, rootfs.ErrRenamedFile) || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("old name only: err = %v, want ErrRenamedFile", err)
	}
	if err := os.WriteFile(filepath.Join(root, "app.yaml"), []byte("x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := load(); err != nil {
		t.Fatalf("both files: err = %v", err)
	}
}
