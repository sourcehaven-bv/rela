package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// newProject writes a project that is set up, or not, and returns its root.
func newProject(t *testing.T, setUp bool) string {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, root, "schema.yaml", testSchema)
	if setUp {
		writeTestFile(t, root, "data-entry.yaml", testDataEntry)
	}
	return root
}

func openLocal(t *testing.T, root string, opts ...relaapp.LocalOption) *relaapp.LocalProject {
	t.Helper()
	require.NoError(t, relaapp.PrepareProcess())
	l, err := relaapp.OpenLocal(context.Background(), LocalOpener{}, root, opts...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	return l
}

type stubUI struct{}

func (stubUI) Mount(*http.ServeMux)           {}
func (stubUI) MountAPI(*http.ServeMux)        {}
func (stubUI) Root() http.Handler             { return http.NotFoundHandler() }
func (stubUI) EditorBundle() (js, css []byte) { return nil, nil }

func testUI() uihost.Builder { return func(uihost.Host) uihost.UI { return stubUI{} } }

// A request that reaches the handler through a net/http server is refused:
// the project is for an in-process UI host only.
func TestHandler_RefusesNetworkRequests(t *testing.T) {
	l := openLocal(t, newProject(t, true))
	h, err := l.Handler(testUI())
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/_schema", http.NoBody))
	require.Equal(t, http.StatusOK, rec.Code, "an in-process request is served")

	srv := httptest.NewServer(h)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/v1/_schema")
	require.NoError(t, err)
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)

	again, err := l.Handler(testUI())
	require.NoError(t, err)
	assert.Same(t, h, again, "the handler is built once")
}

// Start, Stop, Close and requests may race; Close waits for all of them

type nopSink struct{}

func (nopSink) Notify(relaapp.Notice) {}
func (nopSink) Badge(int)             {}

// A project without data-entry.yaml serves nothing until setup is written;
// writing it spends the object, and a reopen is set up.
func TestLocalProject_Setup(t *testing.T) {
	root := newProject(t, false)
	l := openLocal(t, root)
	ctx := context.Background()
	require.True(t, l.NeedsSetup())
	_, err := l.Handler(testUI())
	require.ErrorIs(t, err, relaapp.ErrNeedsSetup)
	require.ErrorIs(t, l.Start(ctx), relaapp.ErrNeedsSetup)
	require.ErrorIs(t, l.Notices(ctx, nopSink{}), relaapp.ErrNeedsSetup)
	assert.Equal(t, []string{"doc"}, l.Schema().EntityTypes)

	require.NoError(t, l.WriteSetup(ctx, "Notes"))
	require.ErrorIs(t, l.WriteSetup(ctx, "Notes"), relaapp.ErrClosed)
	require.ErrorIs(t, l.Start(ctx), relaapp.ErrClosed)
	require.NoError(t, l.Close())

	again := openLocal(t, root)
	require.False(t, again.NeedsSetup())
	assert.Equal(t, "Notes", again.Name())
	_, ok := again.QuickEntry()
	assert.False(t, ok, "a project without quick_entry has no hotkey")
}

func TestLocalProject_QuickEntry(t *testing.T) {
	root := newProject(t, false)
	_, ok := openLocal(t, root).QuickEntry()
	assert.False(t, ok, "a project that needs setup has no hotkey")

	root = newProject(t, false)
	writeTestFile(t, root, "data-entry.yaml", `app:
  name: Test
forms:
  new_doc:
    entity_type: doc
    fields:
      - property: title
quick_entry:
  form: new_doc
  shortcut: CmdOrCtrl+Shift+K
`)
	accel, ok := openLocal(t, root).QuickEntry()
	require.True(t, ok)
	assert.Equal(t, "CmdOrCtrl+Shift+K", accel)
}

func TestSettings_RefusedWithoutKeychain(t *testing.T) {
	_, err := openLocal(t, newProject(t, true)).Settings(context.Background())
	require.ErrorIs(t, err, relaapp.ErrNoKeychain)
}

// The settings view never carries a secret value, in any field of its
// JSON form.
func TestSettingsView_JSONHoldsNoSecret(t *testing.T) {
	const secret = "s3cr3t-value-never-shown"
	l := openLocal(t, newProject(t, true), relaapp.WithKeychain(newFakeKeychain()))
	ctx := context.Background()
	s, err := l.Settings(ctx)
	require.NoError(t, err)
	require.NoError(t, s.SetSecret("API_KEY", secret))

	view, err := s.View(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"API_KEY"}, view.Secrets)
	data, err := json.Marshal(view)
	require.NoError(t, err)
	assert.NotContains(t, string(data), secret)

	require.NoError(t, s.DeleteSecret("API_KEY"))
	require.NoError(t, l.Close())
	_, err = s.View(ctx)
	require.ErrorIs(t, err, relaapp.ErrClosed)
	require.ErrorIs(t, s.SetSecret("X", "y"), relaapp.ErrClosed)
}

func TestSettings_SaveFile(t *testing.T) {
	l := openLocal(t, newProject(t, true), relaapp.WithKeychain(newFakeKeychain()))
	ctx := context.Background()
	s, err := l.Settings(ctx)
	require.NoError(t, err)

	_, err = s.SaveFile(ctx, relaapp.SettingsFile(0), "x: 1")
	require.Error(t, err, "an unknown file is refused")
	_, err = s.SaveFile(ctx, relaapp.SettingsFile(42), "x: 1")
	require.Error(t, err)

	reopen, err := s.SaveFile(ctx, relaapp.AISettings, "")
	require.NoError(t, err)
	assert.False(t, reopen)
	reopen, err = s.SaveFile(ctx, relaapp.MailSettings, "")
	require.NoError(t, err)
	assert.True(t, reopen, "the mail sender is built when the project opens")
	_, err = s.SaveFile(ctx, relaapp.AISettings, "api_key: nope\n")
	require.Error(t, err, "a key in ai settings is refused")
}

// Secrets belong to the place a project was set up at. Opening it through
// a symlink reaches the same place; a copy reached through a symlink is
// another place and does not read them until the user trusts it.
func TestOpenLocal_SymlinkedCopyIsUntrusted(t *testing.T) {
	kc := newFakeKeychain()
	ctx := context.Background()
	root := newProject(t, true)
	l := openLocal(t, root, relaapp.WithKeychain(kc))
	s, err := l.Settings(ctx)
	require.NoError(t, err)
	require.NoError(t, s.SetSecret("API_KEY", "v"))
	require.NoError(t, l.Close())

	links := t.TempDir()
	same := filepath.Join(links, "same")
	require.NoError(t, os.Symlink(root, same))
	view := projectSettingsView(t, openLocal(t, same, relaapp.WithKeychain(kc)))
	assert.False(t, view.Untrusted, "a symlink to the project is the same place")

	cp := filepath.Join(t.TempDir(), "copy")
	copyDir(t, root, cp)
	link := filepath.Join(links, "copy")
	require.NoError(t, os.Symlink(cp, link))
	copied := openLocal(t, link, relaapp.WithKeychain(kc))
	want, err := filepath.EvalSymlinks(cp)
	require.NoError(t, err)
	assert.Equal(t, want, copied.Opened())
	view = projectSettingsView(t, copied)
	assert.True(t, view.Untrusted, "a copy does not get the keychain secrets")
}

func projectSettingsView(t *testing.T, l *relaapp.LocalProject) relaapp.SettingsView {
	t.Helper()
	s, err := l.Settings(context.Background())
	require.NoError(t, err)
	v, err := s.View(context.Background())
	require.NoError(t, err)
	require.NoError(t, l.Close())
	return v
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	require.NoError(t, filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if strings.HasSuffix(path, ".lock") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	}))
}
