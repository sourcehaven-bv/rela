//go:build !sqlite

package localproject

import (
	"context"
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/project"
)

// ErrNeedsSQLite refuses what only the sqlite build can do.
var ErrNeedsSQLite = errors.New("rela documents need the sqlite build")

// DocumentsSupported reports false: only the sqlite build opens documents.
func DocumentsSupported() bool { return false }

// hasProjectDatabase reports false: only the sqlite build keeps a project in
// a database.
func hasProjectDatabase(string) bool { return false }

// IsDocument reports false: a document is a database, which only the
// sqlite build opens.
func IsDocument(string) bool { return false }

// DocumentName is never asked for outside the sqlite build.
func DocumentName(path string) string { return path }

// DocumentContext refuses: only the sqlite build opens documents.
func DocumentContext(string) (*project.Context, error) { return nil, ErrNeedsSQLite }

// InUse returns err: without sqlite no store holds an exclusive lock.
func InUse(err error) error { return err }

// InspectFiles has no database to inspect in this build.
func InspectFiles(context.Context, string) (map[string][]byte, error) {
	return map[string][]byte{}, nil
}
