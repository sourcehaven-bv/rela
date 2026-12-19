//go:build postgres

package appbuild_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/pgproposals"
)

// proposalStoreFor returns the postgres proposal store in the schema of dsn, on a
// pool of its own.
func proposalStoreFor(t *testing.T, dsn string) proposals.Store {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	st, err := pgproposals.New(pool)
	require.NoError(t, err)
	return st
}
