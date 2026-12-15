//go:build sqlite || postgres

package appbuild_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
)

// TestCloseWritesQueuedAuditRecords pins that Close writes the queued audit
// records before it closes the database that they go to (BUG-QX9X6DZ).
func TestCloseWritesQueuedAuditRecords(t *testing.T) {
	const queued = 500
	root, dsn := writeMinimalProject(t), backendtest.DSN(t)
	svc, err := newOnDisk(t, dsn, root)
	require.NoError(t, err)
	for range queued {
		svc.Audit().Record(audit.Record{Op: audit.OpDeniedWrite})
	}
	require.NoError(t, svc.Close())

	again, err := newOnDisk(t, dsn, root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = again.Close() })
	v, err := again.AuditLog().Verify(context.Background())
	require.NoError(t, err)
	require.Nil(t, v.Break)
	require.EqualValues(t, queued, v.Rows)
}
