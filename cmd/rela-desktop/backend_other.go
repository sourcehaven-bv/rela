//go:build !sqlite

package main

import (
	"context"

	"github.com/Sourcehaven-BV/rela/internal/localproject"
)

// newDocumentFromTemplate refuses: only the sqlite build creates documents.
func newDocumentFromTemplate(context.Context, string, string) error {
	return localproject.ErrNeedsSQLite
}

// storeDocumentConfig refuses: only the sqlite build opens documents.
func storeDocumentConfig(context.Context, string, string, []byte) error {
	return localproject.ErrNeedsSQLite
}

// The database actions refuse: only the sqlite build has a project
// database.
func importConfigOp(context.Context, string, string) (string, error) {
	return "", localproject.ErrNeedsSQLite
}

func exportConfigOp(context.Context, string, string) (string, error) {
	return "", localproject.ErrNeedsSQLite
}

func importDataOp(context.Context, string, string) (string, error) {
	return "", localproject.ErrNeedsSQLite
}

func exportDataOp(context.Context, string, string) (string, error) {
	return "", localproject.ErrNeedsSQLite
}
