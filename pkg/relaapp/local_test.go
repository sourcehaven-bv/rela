package relaapp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

const testSchema = `version: "1.0"
entities:
  doc:
    label: Document
    id_prefix: DOC
    id_type: sequential
    properties:
      title:
        type: string
`

const testDataEntry = "app:\n  name: Test\n"

// fakeKeychain keeps items in memory.
type fakeKeychain struct {
	mu    sync.Mutex
	items map[string]string
}

func newFakeKeychain() *fakeKeychain { return &fakeKeychain{items: map[string]string{}} }

func (f *fakeKeychain) Get(service, user string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.items[service+"|"+user]
	if !ok {
		return "", ErrKeychainNotFound
	}
	return v, nil
}

func (f *fakeKeychain) Set(service, user, secret string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[service+"|"+user] = secret
	return nil
}

func (f *fakeKeychain) Delete(service, user string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.items[service+"|"+user]; !ok {
		return ErrKeychainNotFound
	}
	delete(f.items, service+"|"+user)
	return nil
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

// newProject writes a project that is set up, or not, and returns its root.
func newProject(t *testing.T, setUp bool) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "schema.yaml", testSchema)
	if setUp {
		writeFile(t, root, "data-entry.yaml", testDataEntry)
	}
	return root
}

func open(t *testing.T, root string, opts ...LocalOption) *LocalProject {
	t.Helper()
	require.NoError(t, PrepareProcess())
	l, err := OpenLocal(context.Background(), root, opts...)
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
	l := open(t, newProject(t, true))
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
// and everything after it fails cleanly.
func TestLocalProject_ConcurrentCloseStartStop(t *testing.T) {
	l := open(t, newProject(t, true))
	h, err := l.Handler(testUI())
	require.NoError(t, err)
	ctx := context.Background()

	entered := make(chan struct{})
	slow := &localHandler{l: l, next: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
	})}
	slowDone := make(chan struct{})
	go func() {
		defer close(slowDone)
		slow.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	}()
	<-entered

	sink := &badgeSink{first: make(chan struct{})}
	noticesDone := make(chan error, 1)
	go func() { noticesDone <- l.Notices(ctx, sink) }()
	<-sink.first

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if startErr := l.Start(ctx); startErr != nil {
				assert.ErrorIs(t, startErr, ErrClosed)
			}
		})
		wg.Go(l.Stop)
		wg.Go(func() {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/_schema", http.NoBody))
			assert.Contains(t, []int{http.StatusOK, http.StatusServiceUnavailable}, rec.Code)
		})
	}
	wg.Go(func() { assert.NoError(t, l.Close()) })
	wg.Wait()

	select {
	case <-slowDone:
	default:
		t.Fatal("Close returned while a request was still running")
	}
	select {
	case noticesErr := <-noticesDone:
		require.NoError(t, noticesErr)
	default:
		t.Fatal("Close returned while notices were still running")
	}
	assert.Equal(t, 0, sink.last(), "the badge is cleared when notices stop")

	require.NoError(t, l.Close(), "Close is idempotent")
	require.ErrorIs(t, l.Start(ctx), ErrClosed)
	_, err = l.Handler(testUI())
	require.ErrorIs(t, err, ErrClosed)
	_, err = l.Spaces(ctx)
	require.ErrorIs(t, err, ErrClosed)
	require.ErrorIs(t, l.Notices(ctx, nopSink{}), ErrClosed)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/_schema", http.NoBody))
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

// badgeSink records the last badge and signals the first.
type badgeSink struct {
	mu    sync.Mutex
	n     int
	seen  bool
	first chan struct{}
}

func (*badgeSink) Notify(Notice) {}

func (b *badgeSink) Badge(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n = n
	if !b.seen {
		b.seen = true
		close(b.first)
	}
}

func (b *badgeSink) last() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.n
}

// Close waits for a request that honors its context, and leaves the
// project open with ErrDrainTimeout when one ignores it. WriteSetup does
// the same and writes nothing.
func TestLocalProject_DrainTimeout(t *testing.T) {
	old := drainTimeout
	drainTimeout = 200 * time.Millisecond
	t.Cleanup(func() { drainTimeout = old })

	for _, tc := range []struct {
		name      string
		honorsCtx bool
		setup     bool
	}{
		{"close, request honors ctx", true, false},
		{"close, request ignores ctx", false, false},
		{"setup, request honors ctx", true, true},
		{"setup, request ignores ctx", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newProject(t, !tc.setup)
			l := open(t, root)
			unblock := make(chan struct{})
			entered := make(chan struct{})
			h := &localHandler{l: l, next: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				close(entered)
				if tc.honorsCtx {
					<-r.Context().Done()
				} else {
					<-unblock
				}
			})}
			done := make(chan struct{})
			go func() {
				defer close(done)
				h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", http.NoBody))
			}()
			<-entered

			var err error
			if tc.setup {
				err = l.WriteSetup(context.Background(), "Notes")
			} else {
				err = l.Close()
			}
			if tc.honorsCtx {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrDrainTimeout)
			}
			if tc.setup {
				_, statErr := os.Stat(filepath.Join(root, "data-entry.yaml"))
				assert.Equal(t, tc.honorsCtx, statErr == nil, "setup is written only after the drain")
			}
			close(unblock)
			<-done
		})
	}
}

// Start after its context ended starts the background work again.
func TestLocalProject_StartAfterContextEnded(t *testing.T) {
	l := open(t, newProject(t, true))
	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, l.Start(ctx))
	l.mu.Lock()
	first := l.bgDone
	l.mu.Unlock()
	cancel()
	<-first

	require.NoError(t, l.Start(context.Background()))
	l.mu.Lock()
	second := l.bgDone
	l.mu.Unlock()
	require.NotNil(t, second)
	select {
	case <-second:
		t.Fatal("the restarted background work ended at once")
	default:
	}
	l.Stop()
}

type nopSink struct{}

func (nopSink) Notify(Notice) {}
func (nopSink) Badge(int)     {}

// A project without data-entry.yaml serves nothing until setup is written;
// writing it spends the object, and a reopen is set up.
func TestLocalProject_Setup(t *testing.T) {
	root := newProject(t, false)
	l := open(t, root)
	ctx := context.Background()
	require.True(t, l.NeedsSetup())
	_, err := l.Handler(testUI())
	require.ErrorIs(t, err, ErrNeedsSetup)
	require.ErrorIs(t, l.Start(ctx), ErrNeedsSetup)
	require.ErrorIs(t, l.Notices(ctx, nopSink{}), ErrNeedsSetup)
	assert.Equal(t, []string{"doc"}, l.Schema().EntityTypes)

	require.NoError(t, l.WriteSetup(ctx, "Notes"))
	require.ErrorIs(t, l.WriteSetup(ctx, "Notes"), ErrClosed)
	require.ErrorIs(t, l.Start(ctx), ErrClosed)
	require.NoError(t, l.Close())

	again := open(t, root)
	require.False(t, again.NeedsSetup())
	assert.Equal(t, "Notes", again.Name())
	_, ok := again.QuickEntry()
	assert.False(t, ok, "a project without quick_entry has no hotkey")
}

func TestLocalProject_QuickEntry(t *testing.T) {
	root := newProject(t, false)
	_, ok := open(t, root).QuickEntry()
	assert.False(t, ok, "a project that needs setup has no hotkey")

	root = newProject(t, false)
	writeFile(t, root, "data-entry.yaml", `app:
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
	accel, ok := open(t, root).QuickEntry()
	require.True(t, ok)
	assert.Equal(t, "CmdOrCtrl+Shift+K", accel)
}

func TestOpenLocal_Refuses(t *testing.T) {
	require.NoError(t, PrepareProcess())
	_, err := OpenLocal(context.Background(), "")
	require.Error(t, err)
	_, err = OpenLocal(context.Background(), newProject(t, true), WithKeychain(nil))
	require.Error(t, err)

	prepared.Store(false)
	defer prepared.Store(true)
	_, err = OpenLocal(context.Background(), newProject(t, true))
	require.ErrorIs(t, err, ErrNotPrepared)
}

func TestSettings_RefusedWithoutKeychain(t *testing.T) {
	_, err := open(t, newProject(t, true)).Settings(context.Background())
	require.ErrorIs(t, err, ErrNoKeychain)
}

// The settings view never carries a secret value, in any field of its
// JSON form.
func TestSettingsView_JSONHoldsNoSecret(t *testing.T) {
	const secret = "s3cr3t-value-never-shown"
	l := open(t, newProject(t, true), WithKeychain(newFakeKeychain()))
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
	require.ErrorIs(t, err, ErrClosed)
	require.ErrorIs(t, s.SetSecret("X", "y"), ErrClosed)
}

func TestSettings_SaveFile(t *testing.T) {
	l := open(t, newProject(t, true), WithKeychain(newFakeKeychain()))
	ctx := context.Background()
	s, err := l.Settings(ctx)
	require.NoError(t, err)

	_, err = s.SaveFile(ctx, SettingsFile(0), "x: 1")
	require.Error(t, err, "an unknown file is refused")
	_, err = s.SaveFile(ctx, SettingsFile(42), "x: 1")
	require.Error(t, err)

	reopen, err := s.SaveFile(ctx, AISettings, "")
	require.NoError(t, err)
	assert.False(t, reopen)
	reopen, err = s.SaveFile(ctx, MailSettings, "")
	require.NoError(t, err)
	assert.True(t, reopen, "the mail sender is built when the project opens")
	_, err = s.SaveFile(ctx, AISettings, "api_key: nope\n")
	require.Error(t, err, "a key in ai settings is refused")
}

// Secrets belong to the place a project was set up at. Opening it through
// a symlink reaches the same place; a copy reached through a symlink is
// another place and does not read them until the user trusts it.
func TestOpenLocal_SymlinkedCopyIsUntrusted(t *testing.T) {
	kc := newFakeKeychain()
	ctx := context.Background()
	root := newProject(t, true)
	l := open(t, root, WithKeychain(kc))
	s, err := l.Settings(ctx)
	require.NoError(t, err)
	require.NoError(t, s.SetSecret("API_KEY", "v"))
	require.NoError(t, l.Close())

	links := t.TempDir()
	same := filepath.Join(links, "same")
	require.NoError(t, os.Symlink(root, same))
	view := settingsView(t, open(t, same, WithKeychain(kc)))
	assert.False(t, view.Untrusted, "a symlink to the project is the same place")

	cp := filepath.Join(t.TempDir(), "copy")
	copyDir(t, root, cp)
	link := filepath.Join(links, "copy")
	require.NoError(t, os.Symlink(cp, link))
	copied := open(t, link, WithKeychain(kc))
	want, err := filepath.EvalSymlinks(cp)
	require.NoError(t, err)
	assert.Equal(t, want, copied.Opened())
	view = settingsView(t, copied)
	assert.True(t, view.Untrusted, "a copy does not get the keychain secrets")
}

func settingsView(t *testing.T, l *LocalProject) SettingsView {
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
