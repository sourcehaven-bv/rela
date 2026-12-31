//go:build sqlite

package cli

import (
	"context"

	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
)

func runDBCopy(ctx context.Context, src, dst string) error {
	return sqlitedb.CopyVerified(ctx, src, dst)
}
