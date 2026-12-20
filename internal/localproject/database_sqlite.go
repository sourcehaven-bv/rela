//go:build sqlite

package localproject

import (
	"context"
	"os"
	"path/filepath"

	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
)

// hasProjectDatabase reports whether dir holds a project database. A project
// whose config lives in its database has no schema file on disk, so this is
// what makes such a directory recognizable as a project.
func hasProjectDatabase(dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	info, err := os.Lstat(filepath.Join(abs, project.CacheDir, DatabaseFileName))
	return err == nil && info.Mode().IsRegular()
}

// DatabaseFileName is the project database inside a folder project's
// cache directory. appbuild names the same file; a test in the desktop's
// composition root pins the two together.
const DatabaseFileName = "rela.db"

// InspectFiles lists config files and reads app.yaml and data-entry.yaml.
// When preview.json is present, it reads every config file's contents
// so checkPreview can validate the preview.
func InspectFiles(ctx context.Context, path string) (map[string][]byte, error) {
	if !IsDocument(path) {
		if !hasProjectDatabase(path) {
			return map[string][]byte{}, nil
		}
		path = filepath.Join(path, project.CacheDir, DatabaseFileName)
	}
	return sqlitedb.InspectConfig(ctx, path)
}
