package relaapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/pkg/uihost"
	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

// fakeOpener opens a fakeBackend; the real backend is wired and tested in
// cmd/rela-desktop.
type fakeOpener struct{}

func (fakeOpener) Open(path string, _ Keychain) (Backend, error) {
	_, err := os.Stat(filepath.Join(path, "data-entry.yaml"))
	return &fakeBackend{root: path, needsSetup: err != nil}, nil
}

// fakeBackend serves 200, runs background work until its ctx ends, and
// reports a zero badge from its notifier.
type fakeBackend struct {
	mu         sync.Mutex
	root       string
	needsSetup bool
}

func (f *fakeBackend) Root() string                                      { return f.root }
func (f *fakeBackend) Opened() string                                    { return f.root }
func (f *fakeBackend) Name() string                                      { return "Test" }
func (f *fakeBackend) Schema() uihost.SchemaSummary                      { return uihost.SchemaSummary{} }
func (f *fakeBackend) UIConfig() *uiconf.Config                          { return nil }
func (f *fakeBackend) Spaces(context.Context) []Space                    { return nil }
func (f *fakeBackend) Close() error                                      { return nil }
func (f *fakeBackend) Settings(context.Context) (SettingsBackend, error) { return nil, ErrNoKeychain }

func (f *fakeBackend) NeedsSetup() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.needsSetup
}

func (f *fakeBackend) Handler(uihost.Builder) http.Handler {
	return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
}

func (f *fakeBackend) StartBackground(ctx context.Context) (<-chan struct{}, error) {
	done := make(chan struct{})
	go func() { <-ctx.Done(); close(done) }()
	return done, nil
}

func (f *fakeBackend) RunNotifier(ctx context.Context, _ func(Notice), badge func(int)) error {
	badge(1)
	<-ctx.Done()
	badge(0)
	return nil
}

func (f *fakeBackend) WriteSetup(context.Context, string) error {
	return os.WriteFile(filepath.Join(f.root, "data-entry.yaml"), []byte("app:\n  name: Notes\n"), 0o600)
}

// newProject returns a project root that is set up, or not.
func newProject(t *testing.T, setUp bool) string {
	t.Helper()
	root := t.TempDir()
	if setUp {
		require.NoError(t, os.WriteFile(filepath.Join(root, "data-entry.yaml"), []byte("app: {}\n"), 0o600))
	}
	return root
}

func open(t *testing.T, root string, opts ...LocalOption) *LocalProject {
	t.Helper()
	require.NoError(t, PrepareProcess())
	l, err := OpenLocal(context.Background(), fakeOpener{}, root, opts...)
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

func TestOpenLocal_Refuses(t *testing.T) {
	require.NoError(t, PrepareProcess())
	ctx := context.Background()
	_, err := OpenLocal(ctx, nil, newProject(t, true))
	require.Error(t, err)
	_, err = OpenLocal(ctx, fakeOpener{}, "")
	require.Error(t, err)
	_, err = OpenLocal(ctx, fakeOpener{}, newProject(t, true), WithKeychain(nil))
	require.Error(t, err)

	prepared.Store(false)
	defer prepared.Store(true)
	_, err = OpenLocal(ctx, fakeOpener{}, newProject(t, true))
	require.ErrorIs(t, err, ErrNotPrepared)
}
