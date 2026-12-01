package relaapp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/dataentry/uiconfig"
	"github.com/Sourcehaven-BV/rela/internal/desktopnotify"
	"github.com/Sourcehaven-BV/rela/internal/localproject"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// drainTimeout bounds how long Close and WriteSetup wait for requests in
// flight. Tests shorten it.
var drainTimeout = 5 * time.Second

// LocalOption configures [OpenLocal].
type LocalOption func(*localOptions)

type localOptions struct {
	keychain    Keychain
	keychainSet bool
}

// WithKeychain keeps the project's secrets and connector tokens in kc.
// Without it the project reads secrets from its .rela folder only and has
// no [Settings].
//
// Nil: rejected by [OpenLocal].
func WithKeychain(kc Keychain) LocalOption {
	return func(o *localOptions) { o.keychain, o.keychainSet = kc, true }
}

// LocalProject is one project opened by [OpenLocal]. It is safe for
// concurrent use. Close it when done.
type LocalProject struct {
	p      *localproject.Project
	base   context.Context //nolint:containedctx // the project's lifetime; Close cancels everything under it
	cancel context.CancelFunc

	mu       sync.Mutex
	closed   bool
	spent    bool
	inflight sync.WaitGroup
	tasks    sync.WaitGroup
	handler  http.Handler
	bgStop   context.CancelFunc
	bgDone   <-chan struct{}

	closeOnce sync.Once
	closeErr  error
}

// OpenLocal opens the project at path, a folder or a .rela document. The
// path is made absolute with its symlinks resolved; [LocalProject.Opened]
// returns that form. It fails with [ErrInUse] when another process holds
// the project, and with [ErrNotPrepared] before [PrepareProcess].
func OpenLocal(_ context.Context, path string, opts ...LocalOption) (*LocalProject, error) {
	if !prepared.Load() {
		return nil, ErrNotPrepared
	}
	if path == "" {
		return nil, errors.New("relaapp: empty path")
	}
	var o localOptions
	for _, opt := range opts {
		opt(&o)
	}
	if o.keychainSet && o.keychain == nil {
		return nil, errors.New("relaapp: nil keychain")
	}
	var kc localproject.Keychain
	if o.keychain != nil {
		kc = o.keychain
	}
	p, err := localproject.Open(path, kc) //nolint:contextcheck // opening reads local files and takes no ctx
	if err != nil {
		return nil, err
	}
	base, cancel := context.WithCancel(context.Background())
	return &LocalProject{p: p, base: base, cancel: cancel}, nil
}

// Root is the project root; for a document, its private workspace.
func (l *LocalProject) Root() string { return l.p.Root() }

// Opened is the canonical path the project was opened from: its folder,
// or a document's .rela file.
func (l *LocalProject) Opened() string { return l.p.Opened() }

// Name is the display name: a document's file name, else the app name in
// data-entry.yaml, else the folder name.
func (l *LocalProject) Name() string { return l.p.Name() }

// NeedsSetup reports whether the project has no data-entry.yaml yet.
func (l *LocalProject) NeedsSetup() bool { return l.p.NeedsSetup() }

// Schema summarizes the project's schema, for a setup screen.
func (l *LocalProject) Schema() uihost.SchemaSummary { return l.p.Schema() }

// QuickEntry is the desktop hotkey of the project's quick entry form, and
// whether the project declares one. It is false while the project needs
// setup or its data-entry.yaml cannot be read.
func (l *LocalProject) QuickEntry() (accel string, ok bool) {
	cfg := l.p.UIConfig()
	if cfg == nil {
		return "", false
	}
	ui, err := uiconfig.Of(cfg)
	if err != nil {
		slog.Warn("quick entry: reading the UI configuration", "project", l.p.Opened(), "error", err)
	}
	if ui.QuickEntry == nil {
		return "", false
	}
	return ui.QuickEntry.Accelerator(), true
}

// enter admits one operation unless the project is closed. The caller runs
// the returned release when the operation ends; Close waits for it.
func (l *LocalProject) enter() (release func(), err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, ErrClosed
	}
	l.inflight.Add(1)
	return l.inflight.Done, nil
}

// Spaces lists the spaces declared in data-entry.yaml, for a menu.
func (l *LocalProject) Spaces(ctx context.Context) ([]Space, error) {
	release, err := l.enter()
	if err != nil {
		return nil, err
	}
	defer release()
	in := l.p.Spaces(ctx)
	out := make([]Space, len(in))
	for i, s := range in {
		out[i] = Space{ID: s.ID, Label: s.Label}
	}
	return out, nil
}

// Space is one space declared in data-entry.yaml.
type Space struct {
	ID    string
	Label string
}

// Handler returns the data-entry handler, with ui serving the SPA. It is
// built on the first call; later calls return the same handler. The
// handler refuses with 403 a request that came through a net/http server,
// and with 503 once Close began.
//
// Nil: ui is rejected.
func (l *LocalProject) Handler(ui uihost.Builder) (http.Handler, error) {
	if ui == nil {
		return nil, errors.New("relaapp: nil UI builder")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, ErrClosed
	}
	if l.p.NeedsSetup() {
		return nil, ErrNeedsSetup
	}
	if l.handler == nil {
		l.handler = &localHandler{l: l, next: l.p.Handler(ui)}
	}
	return l.handler, nil
}

// localHandler guards and counts the requests to next.
type localHandler struct {
	l    *LocalProject
	next http.Handler
}

// ServeHTTP refuses network requests and requests after Close, and ends a
// request's context when the project closes.
func (h *localHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Context().Value(http.LocalAddrContextKey) != nil {
		http.Error(w, "this project is not served over the network", http.StatusForbidden)
		return
	}
	release, err := h.l.enter()
	if err != nil {
		http.Error(w, "the project is closed", http.StatusServiceUnavailable)
		return
	}
	defer release()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(h.l.base, cancel) //nolint:contextcheck // also cancelled when the project closes
	defer stop()
	h.next.ServeHTTP(w, r.WithContext(ctx))
}

// Start starts the background work: the scheduler, lease watcher, realtime
// and flow workers, and the channel follower. It runs until ctx ends,
// [LocalProject.Stop] or Close. Starting a running project does nothing;
// starting one whose earlier ctx ended starts it again.
func (l *LocalProject) Start(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return ErrClosed
	}
	if l.p.NeedsSetup() {
		return ErrNeedsSetup
	}
	if l.bgDone != nil {
		select {
		case <-l.bgDone:
			l.bgStop()
			l.bgStop, l.bgDone = nil, nil
		default:
			return nil
		}
	}
	runCtx, cancel := context.WithCancel(ctx)
	unlink := context.AfterFunc(l.base, cancel) //nolint:contextcheck // also stops when the project closes
	done, err := l.p.StartBackground(runCtx)
	if err != nil {
		unlink()
		cancel()
		return err
	}
	l.bgStop = func() { unlink(); cancel() }
	l.bgDone = done
	return nil
}

// Stop stops the background work and waits for it. Start may run it
// again.
func (l *LocalProject) Stop() {
	l.mu.Lock()
	stop, done := l.bgStop, l.bgDone
	l.bgStop, l.bgDone = nil, nil
	l.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	<-done
}

// NoticeSink receives what the desktop notification rules produce.
type NoticeSink interface {
	// Notify shows one notice.
	Notify(Notice)
	// Badge sets the count shown on the app icon.
	Badge(count int)
}

// Notice is one notification for an entity that newly matches a rule.
type Notice struct {
	Rule       string
	EntityID   string
	EntityType string
	Title      string
	Body       string
}

// Notices evaluates the project's desktop.yaml rules as the desktop user
// and sends what they produce to sink, until ctx ends or Close. A rule
// only sees rows that user may read.
//
// Nil: sink is rejected.
func (l *LocalProject) Notices(ctx context.Context, sink NoticeSink) error {
	if sink == nil {
		return errors.New("relaapp: nil notice sink")
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return ErrClosed
	}
	if l.p.NeedsSetup() {
		l.mu.Unlock()
		return ErrNeedsSetup
	}
	l.tasks.Add(1)
	l.mu.Unlock()
	defer l.tasks.Done()
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(l.base, cancel) //nolint:contextcheck // also stops when the project closes
	defer stop()
	return l.p.RunNotifier(runCtx,
		func(m desktopnotify.Match) {
			sink.Notify(Notice{
				Rule: m.RuleID, EntityID: m.EntityID, EntityType: m.EntityType, Title: m.Title, Body: m.Body,
			})
		},
		sink.Badge)
}

// WriteSetup writes a data-entry.yaml generated from the schema, named
// appName: into the document, or into the project folder. The project is
// spent afterwards: every call returns [ErrClosed], and the caller opens
// the project again. It returns [ErrDrainTimeout], writing nothing, when
// requests outlive the drain timeout.
func (l *LocalProject) WriteSetup(ctx context.Context, appName string) error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return ErrClosed
	}
	if !l.p.NeedsSetup() {
		l.mu.Unlock()
		return errors.New("relaapp: project already set up")
	}
	l.closed, l.spent = true, true
	l.mu.Unlock()
	l.cancel()
	if !waitTimeout(&l.inflight, drainTimeout) {
		return ErrDrainTimeout
	}
	return l.p.WriteSetup(ctx, appName)
}

// Close stops the background work and the notices, waits a bounded time
// for requests in flight, and closes the project. When requests outlive
// the wait it leaves the project open and returns [ErrDrainTimeout]: a
// leak is safer than closing services under a running request. Later calls
// return the first result.
func (l *LocalProject) Close() error {
	l.closeOnce.Do(func() {
		l.mu.Lock()
		spent := l.spent
		l.closed = true
		l.mu.Unlock()
		l.cancel()
		l.Stop()
		l.tasks.Wait()
		if !waitTimeout(&l.inflight, drainTimeout) {
			slog.Warn("relaapp: requests still running at close; project left open", "project", l.p.Opened())
			l.closeErr = ErrDrainTimeout
			return
		}
		if !spent {
			l.closeErr = l.p.Close()
		}
	})
	return l.closeErr
}

// waitTimeout waits for wg up to d and reports whether it finished.
func waitTimeout(wg *sync.WaitGroup, d time.Duration) bool {
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}
