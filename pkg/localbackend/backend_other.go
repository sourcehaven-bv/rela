//go:build !sqlite

package localbackend

import (
	"context"

	"github.com/Sourcehaven-BV/rela/internal/localproject"
)

// NewDocument refuses: only the sqlite build creates documents.
func NewDocument(context.Context, string, string) error {
	return localproject.ErrNeedsSQLite
}

// storeDocumentConfig refuses: only the sqlite build opens documents.
func storeDocumentConfig(context.Context, string, string, []byte) error {
	return localproject.ErrNeedsSQLite
}

// RenameOldConfig refuses: only the sqlite build has a project database.
func RenameOldConfig(context.Context, string) (bool, error) {
	return false, localproject.ErrNeedsSQLite
}

// The database actions refuse: only the sqlite build has a project
// database.
func ImportConfig(context.Context, string, string) (string, error) {
	return "", localproject.ErrNeedsSQLite
}

func ExportConfig(context.Context, string, string) (string, error) {
	return "", localproject.ErrNeedsSQLite
}

func ImportData(context.Context, string, string) (string, error) {
	return "", localproject.ErrNeedsSQLite
}

func ExportData(context.Context, string, string) (string, error) {
	return "", localproject.ErrNeedsSQLite
}
