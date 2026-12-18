package rootfs

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// renamedFiles maps a config file to the name it had before. A project that
// still has only the old file would otherwise read as having no config at
// all, so the loaders refuse it with [ErrRenamedFile] instead.
var renamedFiles = map[string]string{
	"app.yaml": "data-entry.yaml",
}

// ErrRenamedFile reports a project that has a config file under its old
// name only. It is not an [fs.ErrNotExist], so a layered loader surfaces it
// rather than falling through.
var ErrRenamedFile = errors.New("config file renamed")

// RenamedNames returns the current names of every renamed config file,
// sorted.
func RenamedNames() []string {
	return slices.Sorted(maps.Keys(renamedFiles))
}

// ErrRenamedStored reports a project database that stores a config file
// under its old name only. It matches [ErrRenamedFile], and tells a caller
// that a file rename cannot fix it.
var ErrRenamedStored = fmt.Errorf("%w: stored under its old name in the project database", ErrRenamedFile)

// RenamedStoredError is the error for a project database that stores old but
// not name.
func RenamedStoredError(old, name string) error {
	return fmt.Errorf("%w: %s is now %s; Rela Desktop offers to rename it, or run rela db dump, "+
		"rename the file and run rela db load", ErrRenamedStored, old, name)
}

// RenamedFrom is the old name of config file name, if it was renamed.
func RenamedFrom(name string) (string, bool) {
	old, ok := renamedFiles[name]
	return old, ok
}

// RenamedError is the error for a project that has old but not name.
func RenamedError(old, name string) error {
	return fmt.Errorf("%w: %s is now %s; rename the file (git mv %s %s)", ErrRenamedFile, old, name, old, name)
}

// CheckRenamed returns [RenamedError] when directory root holds config file
// name only under its old name, and nil otherwise. Code that reads a config
// file without a loader calls it, so it does not take the old file for no
// config.
func CheckRenamed(root, name string) error {
	old, ok := RenamedFrom(name)
	if !ok {
		return nil
	}
	if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := os.Stat(filepath.Join(root, old)); err == nil {
		return RenamedError(old, name)
	}
	return nil
}
