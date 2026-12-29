//go:build !sqlite

package cli

import (
	"context"
	"errors"
)

func runDBCopy(context.Context, string, string) error {
	return errors.New("database backup and restore require the SQLite build (rela-sqlite)")
}
