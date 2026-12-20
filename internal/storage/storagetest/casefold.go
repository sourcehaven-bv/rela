// Package storagetest holds storage.FS fakes for tests.
package storagetest

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

// CaseInsensitiveFS wraps an FS so that names differing only in case name
// the same file, as on the default file systems of macOS and Windows. It
// lets a test on a case-sensitive file system (Linux CI, MemFS) show a bug
// that only a case-insensitive one triggers.
//
// It copies the behavior of APFS that matters to a store. A name resolves
// to the existing entry whose name folds to it. Writing to an existing
// entry keeps that entry's spelling. Renaming an entry onto a case variant
// of its own name changes the spelling; renaming it onto another entry that
// folds to the target replaces that entry and keeps its spelling.
//
// It folds case with strings.EqualFold. It does not model Unicode
// normalization, which APFS also ignores in names, so it fits ASCII names
// such as entity ids and faces. A lookup and the action that follows are
// not atomic.
type CaseInsensitiveFS struct {
	FS storage.FS
}

// NewCaseInsensitiveFS wraps inner.
func NewCaseInsensitiveFS(inner storage.FS) *CaseInsensitiveFS {
	return &CaseInsensitiveFS{FS: inner}
}

// resolve returns path with every existing component in its stored
// spelling; components that do not exist keep the given spelling. Paths
// are absolute, as rooted.FS passes them.
func (c *CaseInsensitiveFS) resolve(path string) string {
	path = filepath.Clean(path)
	cur := filepath.VolumeName(path) + string(filepath.Separator)
	rest := strings.TrimPrefix(path, cur)
	if rest == "" {
		return path
	}
	parts := strings.Split(rest, string(filepath.Separator))
	for i, part := range parts {
		name, ok := c.lookup(cur, part)
		if !ok {
			return filepath.Join(append([]string{cur}, parts[i:]...)...)
		}
		cur = filepath.Join(cur, name)
	}
	return cur
}

// lookup returns the stored name in dir that folds to name, preferring an
// exact match.
func (c *CaseInsensitiveFS) lookup(dir, name string) (string, bool) {
	entries, err := c.FS.ReadDir(dir)
	if err != nil {
		return "", false
	}
	found := ""
	for _, e := range entries {
		if e.Name() == name {
			return name, true
		}
		if found == "" && strings.EqualFold(e.Name(), name) {
			found = e.Name()
		}
	}
	return found, found != ""
}

func (c *CaseInsensitiveFS) ReadFile(path string) ([]byte, error) {
	return c.FS.ReadFile(c.resolve(path))
}

func (c *CaseInsensitiveFS) WriteFile(path string, data []byte, perm os.FileMode) error {
	return c.FS.WriteFile(c.resolve(path), data, perm)
}

func (c *CaseInsensitiveFS) Remove(path string) error {
	return c.FS.Remove(c.resolve(path))
}

// Rename follows the APFS rules in the type comment.
func (c *CaseInsensitiveFS) Rename(oldpath, newpath string) error {
	from := c.resolve(oldpath)
	dir := c.resolve(filepath.Dir(newpath))
	target := filepath.Join(dir, filepath.Base(newpath))
	if existing, ok := c.lookup(dir, filepath.Base(newpath)); ok {
		if other := filepath.Join(dir, existing); other != from {
			target = other
		}
	}
	if target == from {
		return nil
	}
	return c.FS.Rename(from, target)
}

func (c *CaseInsensitiveFS) Stat(path string) (os.FileInfo, error) {
	return c.FS.Stat(c.resolve(path))
}

func (c *CaseInsensitiveFS) MkdirAll(path string, perm os.FileMode) error {
	return c.FS.MkdirAll(c.resolve(path), perm)
}

func (c *CaseInsensitiveFS) ReadDir(path string) ([]os.DirEntry, error) {
	return c.FS.ReadDir(c.resolve(path))
}

func (c *CaseInsensitiveFS) Walk(root string, fn fs.WalkDirFunc) error {
	return c.FS.Walk(c.resolve(root), fn)
}

func (c *CaseInsensitiveFS) Open(path string) (io.ReadCloser, error) {
	return c.FS.Open(c.resolve(path))
}

func (c *CaseInsensitiveFS) Getwd() (string, error) {
	return c.FS.Getwd()
}
