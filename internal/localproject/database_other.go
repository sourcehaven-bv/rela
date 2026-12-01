//go:build !sqlite

package localproject

import (
	"context"
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/project"
)

// errNeedsSQLite refuses what only the sqlite build can do.
var errNeedsSQLite = errors.New("rela documents need the sqlite build")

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

// documentContext refuses: only the sqlite build opens documents.
func documentContext(string) (*project.Context, error) { return nil, errNeedsSQLite }

// storeDocumentConfig refuses: only the sqlite build opens documents.
func storeDocumentConfig(context.Context, string, string, []byte) error { return errNeedsSQLite }

// NewDocumentFromTemplate refuses: only the sqlite build creates documents.
func NewDocumentFromTemplate(context.Context, string, string) error { return errNeedsSQLite }

// RunDatabaseOp refuses: only the sqlite build has a project database.
func RunDatabaseOp(context.Context, DatabaseOp, string, string) (string, error) {
	return "", errNeedsSQLite
}

// inUse returns err: without sqlite no store holds an exclusive lock.
func inUse(err error) error { return err }
