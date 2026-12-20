package config

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

func TestFSLoaderRefusesRenamedFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "data-entry.yaml"), []byte("x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := NewFSLoader(storage.NewOsFS(), root)
	if _, err := l.Load(context.Background(), "app.yaml"); !errors.Is(err, ErrRenamedFile) {
		t.Fatalf("err = %v, want ErrRenamedFile", err)
	}
	if err := os.Rename(filepath.Join(root, "data-entry.yaml"), filepath.Join(root, "other.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Load(context.Background(), "app.yaml"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("without the old file: err = %v, want not-exist", err)
	}
}
