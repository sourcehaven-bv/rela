//go:build sqlite

package relaserver

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/audit"
)

// TestServerClose_WritesQueuedAuditRecords pins that a stopping server closes
// its services: the queued audit records are in the database, and the database
// is free again (BUG-QX9X6DZ).
func TestServerClose_WritesQueuedAuditRecords(t *testing.T) {
	const queued = 500
	f := &serverFlags{projectDir: diskProject(t), bind: "127.0.0.1", port: "8080", principalHeader: "X-User"}
	svc, err := discoverProject(f)
	require.NoError(t, err)
	srv, err := newServer(context.Background(), f, svc, nil)
	require.NoError(t, err)
	for range queued {
		svc.Audit().Record(audit.Record{Op: audit.OpDeniedWrite})
	}
	srv.close()

	again, err := discoverProject(f)
	require.NoError(t, err)
	t.Cleanup(func() { _ = again.Close() })
	v, err := again.AuditLog().Verify(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, queued, v.Rows)
}
