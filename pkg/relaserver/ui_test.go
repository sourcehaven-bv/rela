//go:build !postgres && !memorybackend && !sqlite

package relaserver

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// stubUI answers "ui" at its root and mounts nothing else.
type stubUI struct{}

func (stubUI) Mount(*http.ServeMux)    {}
func (stubUI) MountAPI(*http.ServeMux) {}
func (stubUI) Root() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ui") })
}
func (stubUI) EditorBundle() (js, css []byte) { return nil, nil }

// uiServer starts a server over a minimal project with opts.
func uiServer(t *testing.T, opts ...Option) *server {
	t.Helper()
	t.Setenv(httpapi.EnvDataEntryUserVar, "alice")
	dir := t.TempDir()
	schema := "entities:\n  note:\n    id_type: sequential\n    id_prefix: N\n    label: Note\n" +
		"    properties:\n      title: {type: string}\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "schema.yaml"), []byte(schema), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "data-entry.yaml"), []byte("app:\n  name: T\n"), 0o600))
	ui, err := newUIOptions(opts)
	require.NoError(t, err)
	f := &serverFlags{projectDir: dir, bind: "127.0.0.1", port: "8080", jwtHeader: "X-Auth-Assertion", ui: ui}
	svc, err := discoverProject(f)
	require.NoError(t, err)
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

// TestHeadless_ServerWithoutUI pins that a server without WithUI is API-only:
// `/` is the pointer to the API and co-editing answers 404.
func TestHeadless_ServerWithoutUI(t *testing.T) {
	srv := uiServer(t)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, localGet("/"))
	want := httptest.NewRecorder()
	httpapi.HeadlessRoot().ServeHTTP(want, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, want.Body.String(), rec.Body.String())

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, localGet(httpapi.CollabPathPrefix+"note/N-1"))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// TestServer_WithUI pins that WithUI serves the UI at `/` and WithCollab
// turns the co-editing route on (a plain GET is refused as no upgrade, not
// 404).
func TestServer_WithUI(t *testing.T) {
	build := func(uihost.Host) uihost.UI { return stubUI{} }
	srv := uiServer(t, WithUI(build), WithCollab("build-1"))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, localGet("/"))
	assert.Equal(t, "ui", rec.Body.String())

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, localGet(httpapi.CollabPathPrefix+"note/N-1"))
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

// localGet is a GET for path on the server's own loopback host.
func localGet(path string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, http.NoBody)
	r.Host = "127.0.0.1:8080"
	r.Header.Set("Origin", "http://127.0.0.1:8080")
	return r
}

// TestServer_WithUIWithoutCollab pins that WithUI alone leaves co-editing
// off: the relay has no build id to admit clients by.
func TestServer_WithUIWithoutCollab(t *testing.T) {
	build := func(uihost.Host) uihost.UI { return stubUI{} }
	srv := uiServer(t, WithUI(build))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, localGet(httpapi.CollabPathPrefix+"note/N-1"))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}
