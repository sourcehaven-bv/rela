package relaserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
)

const cfgSchema = `version: "1.0"
types:
  status:
    values: [open, doing, done]
entities:
  task:
    label: Task
    id_prefix: TSK
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      notes:
        type: string
      state:
        type: status
`

const cfgDataEntry = `app:
  name: Tasks
`

const cfgACL = `roles:
  admin:
    read: [task]
    permissions: [config:edit]
  viewer:
    read: [task]
assignments:
  ada: admin
  bob: viewer
`

func call(t *testing.T, srv *server, user, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = srv.addr
	req.Header.Set("Origin", "http://"+srv.addr)
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("X-User", user)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

// writeServerProject writes a project with the task schema, the app and
// acl as its acl.yaml, and returns its directory. It holds no entities.
func writeServerProject(t *testing.T, acl string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"schema.yaml": cfgSchema, "app.yaml": cfgDataEntry, "acl.yaml": acl,
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
	}
	return dir
}

// discoverOnBackend is discoverProject on the backend of the build: a
// private schema on postgres, the project directory on the other builds.
func discoverOnBackend(t *testing.T, f *serverFlags) *appbuild.Services {
	t.Helper()
	svc, err := discoverProject(f, backendtest.Options(t)...)
	require.NoError(t, err)
	return svc
}

// startServer starts a server over the services of f and stops it when the
// test ends.
func startServer(t *testing.T, f *serverFlags, svc *appbuild.Services) *server {
	t.Helper()
	srv, err := newServer(context.Background(), f, svc, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		g := srv.cur.Load()
		g.haltScheduler()
		g.app.StopWatching()
		_ = g.svc.Close()
	})
	return srv
}
