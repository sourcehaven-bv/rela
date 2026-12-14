//go:build sqlite

package relaserver

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/audit"
)

// TestServerClose_WritesQueuedAuditRecords pins that a stopping server closes
// its services: the queued audit records are in the database, and the database
// is free again (BUG-QX9X6DZ).
func TestServerClose_WritesQueuedAuditRecords(t *testing.T) {
	const queued = 500
	f := &serverFlags{projectDir: diskProject(t), bind: "127.0.0.1", port: "8080", principalHeader: "X-User"}
	svc := openServices(t, f)
	srv, err := newServer(context.Background(), f, svc, nil)
	require.NoError(t, err)
	for range queued {
		svc.Audit().Record(audit.Record{Op: audit.OpDeniedWrite})
	}
	require.True(t, srv.close(closeLimit))

	again := openServices(t, f)
	t.Cleanup(func() { _ = again.Close() })
	v, err := again.AuditLog().Verify(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, queued, v.Rows)
}

// TestMain_ClosesTheServicesOnStop pins that the entry point closes the
// services: the refused writes are on record, and the database, which admits
// one opener at a time, opens again.
func TestMain_ClosesTheServicesOnStop(t *testing.T) {
	const refused = 20
	dir := diskProject(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, port, err := net.SplitHostPort(l.Addr().String())
	require.NoError(t, err)
	require.NoError(t, l.Close())

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	exit := make(chan int, 1)
	go func() {
		exit <- Main(ctx, []string{"rela-server", "-project", dir, "-port", port, "-principal-header", "X-User"})
	}()
	base := "http://127.0.0.1:" + port
	require.Eventually(t, func() bool {
		c, dErr := net.Dial("tcp", "127.0.0.1:"+port)
		if dErr == nil {
			_ = c.Close()
		}
		return dErr == nil
	}, 20*time.Second, 20*time.Millisecond)
	for range refused {
		require.Equal(t, http.StatusForbidden, postAs(t, base, "nobody"))
	}
	stop()
	require.Equal(t, 0, <-exit)

	again := openServices(t, &serverFlags{projectDir: dir})
	t.Cleanup(func() { _ = again.Close() })
	v, err := again.AuditLog().Verify(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, refused, v.Rows)
}

func postAs(t *testing.T, base, user string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, base+"/api/v1/tasks",
		strings.NewReader(`{"properties":{"title":"x"}}`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	req.Header.Set("X-User", user)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, res.Body)
	require.NoError(t, res.Body.Close())
	return res.StatusCode
}

// openServices opens the project of f. The option does nothing on this build;
// it shows unparam that callers pass one, as the filesystem build does.
func openServices(t *testing.T, f *serverFlags) *appbuild.Services {
	t.Helper()
	svc, err := discoverProject(f, appbuild.WithInMemorySearch())
	require.NoError(t, err)
	return svc
}
