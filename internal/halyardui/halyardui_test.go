package halyardui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"

	"github.com/Sourcehaven-BV/rela/internal/halyardui/pages"
	"github.com/Sourcehaven-BV/rela/internal/halyardui/source"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

func TestRestrict(t *testing.T) {
	page := func() *halyard.Page {
		return &halyard.Page{
			Lens: "board@1", Props: halyard.Props{"columns": 3},
			Blocks: []halyard.Block{
				{ID: "a", Type: "card@1", Label: "A", Props: halyard.Props{"x": 1}, Class: "c", V: map[string]string{"x": "1"}},
				{ID: "b", Type: baseline.TypeEntryV1, Props: baseline.EntryV1{}.Encode(),
					Decor: []halyard.Decoration{{Name: "badge@1"}}},
			},
			Markup: []halyard.Markup{{ID: "m", Kind: "column@1", Props: halyard.Props{"k": 1}, Start: "a", End: "b"}},
			Links:  []halyard.Link{{ID: "l", Kind: "depends@1", From: "a", To: "b", Props: halyard.Props{"k": 1}}},
		}
	}
	p := page()
	restrict(p, manifest.Caps{})
	a := p.Blocks[0]
	if p.Lens != "" || p.Props != nil || a.Type != baseline.TypeEntryV1 || a.Label != "A" || a.Class != "" || a.V != nil ||
		p.Markup[0].Kind != baseline.TypeSectionV1 || p.Markup[0].Props != nil ||
		p.Links[0].Kind != baseline.TypeRelatedV1 || p.Links[0].Props != nil || p.Blocks[1].Decor != nil {

		t.Fatalf("restricted to the baseline = %+v", p)
	}
	if _, _, ok := baseline.DecodeEntryV1(a.Props); !ok {
		t.Errorf("replacement props %v are not a valid entry@1", a.Props)
	}
	caps, err := manifest.NewCaps("board@1", "card@1", "column@1", "depends@1")
	if err != nil {
		t.Fatal(err)
	}
	p = page()
	restrict(p, caps)
	if p.Lens != "board@1" || p.Blocks[0].Type != "card@1" || p.Blocks[0].Class != "c" ||
		p.Markup[0].Kind != "column@1" || p.Links[0].Kind != "depends@1" {

		t.Errorf("restricted to caps that hold every type = %+v", p)
	}
}

func TestFinish_PositionFollowsContent(t *testing.T) {
	build := func(title string) *halyard.Page {
		p := &halyard.Page{Title: title, Blocks: []halyard.Block{}}
		if err := finish(p, "/x", manifest.Caps{}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b, c := build("one"), build("one"), build("two")
	if a.Position == "" || a.Position != b.Position || a.Position == c.Position {
		t.Fatalf("positions = %q %q %q, want equal for equal pages only", a.Position, b.Position, c.Position)
	}
	if a.Halyard != halyard.Version || a.Path != "/x" {
		t.Errorf("page = %+v", a)
	}
}

func TestGuard(t *testing.T) {
	limits := newStreamLimits(1, 2)
	var sawSlot bool
	var sawWriter http.ResponseWriter
	block := make(chan struct{})
	h := guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stream" {
			if r.URL.Query().Get("hold") != "" {
				<-block
				return
			}
			sawSlot, sawWriter = slotFrom(r.Context()) != nil, w
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}), limits, ctxKey, time.Second)

	serve := func(method, path, ctype, user string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		if user != "" {
			req = req.WithContext(context.WithValue(req.Context(), userKey{}, user))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	tests := []struct {
		name, method, path, ctype string
		want                      int
	}{
		{"json submit", http.MethodPost, Prefix + "/submit", "application/json; charset=utf-8", http.StatusNoContent},
		{"form submit", http.MethodPost, Prefix + "/submit", "application/x-www-form-urlencoded", http.StatusUnsupportedMediaType},
		{"no type", http.MethodPost, Prefix + "/submit", "", http.StatusUnsupportedMediaType},
		{"submit by GET", http.MethodGet, Prefix + "/submit", "", http.StatusNoContent},
		{"page", http.MethodGet, Prefix + "/page", "", http.StatusNoContent},
		{"stream with a trailing slash", http.MethodGet, Prefix + "/stream/", "", http.StatusNoContent},
		{"stream without a key", http.MethodGet, Prefix + "/stream", "", http.StatusUnauthorized},
	}
	for _, tc := range tests {
		if rec := serve(tc.method, tc.path, tc.ctype, ""); rec.Code != tc.want {
			t.Errorf("%s = %d %s, want %d", tc.name, rec.Code, rec.Body, tc.want)
		}
	}

	if rec := serve(http.MethodGet, Prefix+"/stream", "", "alice"); rec.Code != http.StatusOK || !sawSlot {
		t.Fatalf("stream = %d, slot %t", rec.Code, sawSlot)
	}
	dw, ok := sawWriter.(*deadlineWriter)
	if !ok {
		t.Fatalf("stream writer = %T, want the deadline writer", sawWriter)
	}
	if _, err := dw.Write([]byte("x")); err != nil {
		t.Errorf("Write = %v", err)
	}
	dw.Flush()
	if dw.Unwrap() == nil {
		t.Error("Unwrap = nil")
	}

	var held sync.WaitGroup
	for _, user := range []string{"alice", "bob"} {
		held.Go(func() { serve(http.MethodGet, Prefix+"/stream?hold=1", "", user) })
	}
	deadline := time.Now().Add(2 * time.Second)
	for open, _ := limits.counts(""); open != 2 && time.Now().Before(deadline); open, _ = limits.counts("") {
		time.Sleep(time.Millisecond)
	}
	rec := serve(http.MethodGet, Prefix+"/stream", "", "alice")
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), halyard.CodeUnavailable) {
		t.Errorf("alice over her cap = %d %s, want 429 with a problem", rec.Code, rec.Body)
	}
	if rec := serve(http.MethodGet, Prefix+"/stream", "", "carol"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("carol over the global cap = %d %s, want 503", rec.Code, rec.Body)
	}
	close(block)
	held.Wait()
	if open, alice := limits.counts("user:alice"); open != 0 || alice != 0 {
		t.Errorf("open streams = %d, alice's = %d after all ended, want 0", open, alice)
	}
}

type userKey struct{}

// ctxKey is a Host.StreamKey over the user a test puts on the context.
func ctxKey(ctx context.Context) (string, error) {
	user, _ := ctx.Value(userKey{}).(string)
	if user == "" {
		return "", errors.New("no user")
	}
	return "user:" + user, nil
}

// fakeRela serves an entity whose title the test changes.
type fakeRela struct {
	mu    sync.Mutex
	title string
	err   error
}

func (f *fakeRela) set(title string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.title, f.err = title, err
}

func (f *fakeRela) Schema(context.Context) (*v1.Schema, error) {
	return &v1.Schema{Entities: map[string]v1.EntityType{"ticket": {Plural: "tickets",
		Properties: map[string]v1.PropertyDef{"title": {Type: "string"}}}}}, nil
}

func (f *fakeRela) Entity(_ context.Context, _, id string, _ source.Read) (*v1.Entity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return &v1.Entity{ID: id, Type: "ticket", Properties: map[string]any{"title": f.title}}, nil
}

func (f *fakeRela) PatchEntity(context.Context, string, string, source.Patch) (*v1.Entity, error) {
	return nil, errors.New("not used")
}

// fakeWatch runs rounds the test sends and returns the error the test
// sends.
type fakeWatch struct {
	rounds chan struct{}
	end    chan error
	subs   []uihost.LiveSub
}

func (w *fakeWatch) watch(ctx context.Context, subs []uihost.LiveSub, round func(context.Context, []string)) error {
	w.subs = subs
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-w.end:
			return err
		case <-w.rounds:
			round(ctx, []string{"entity"})
		}
	}
}

func newTestProvider(t *testing.T, rela *fakeRela, w *fakeWatch) *provider {
	t.Helper()
	return newTestProviderWith(t, rela, w.watch, &server.Hub{})
}

func newTestProviderWith(t *testing.T, rela *fakeRela,
	watch func(context.Context, []uihost.LiveSub, func(context.Context, []string)) error, hub *server.Hub) *provider {
	t.Helper()
	router, err := pages.New(rela, rela)
	if err != nil {
		t.Fatal(err)
	}
	state := func() uihost.Snapshot {
		return uihost.Snapshot{APIConfig: func(*http.Request) v1.Config { return v1.Config{} }}
	}
	p, err := newProvider(state, router, liveBridge{watch: watch, hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLiveBridge(t *testing.T) {
	const path = "/entity/ticket/TKT-1"
	tests := []struct {
		name  string
		after func(rela *fakeRela, w *fakeWatch)
		check func(t *testing.T, page *halyard.Page, err error)
	}{
		{"change", func(rela *fakeRela, w *fakeWatch) { rela.set("two", nil); w.rounds <- struct{}{} },
			func(t *testing.T, page *halyard.Page, err error) {
				t.Helper()
				if err != nil || !strings.Contains(page.Blocks[0].Label, "TKT-1") || title(t, page) != "two" {
					t.Errorf("page after a change = %+v %v", page, err)
				}
			}},
		{"gone", func(rela *fakeRela, w *fakeWatch) {
			rela.set("", &source.APIError{Status: http.StatusNotFound})
			w.rounds <- struct{}{}
		}, func(t *testing.T, _ *halyard.Page, err error) {
			t.Helper()
			if !errors.Is(err, server.ErrNotFound) {
				t.Errorf("error after the entity went = %v, want ErrNotFound", err)
			}
		}},
		{"config changed", func(_ *fakeRela, w *fakeWatch) { w.end <- uihost.ErrWatchConfigChanged },
			func(t *testing.T, _ *halyard.Page, err error) {
				t.Helper()
				if !errors.Is(err, uihost.ErrWatchConfigChanged) || !errors.Is(err, server.ErrReload) {
					t.Errorf("error after the configuration changed = %v, want a reload", err)
				}
			}},
		{"broken", func(_ *fakeRela, w *fakeWatch) { w.end <- errors.New("broken") },
			func(t *testing.T, _ *halyard.Page, err error) {
				t.Helper()
				if err == nil || errors.Is(err, server.ErrReload) {
					t.Errorf("error after the watch broke = %v, want a failure, not a reload", err)
				}
			}},
		{"expired", func(_ *fakeRela, w *fakeWatch) { w.end <- uihost.ErrWatchExpired },
			func(t *testing.T, _ *halyard.Page, err error) {
				t.Helper()
				if !errors.Is(err, uihost.ErrWatchExpired) || !errors.Is(err, server.ErrReload) ||
					errors.Is(err, server.ErrNotFound) {

					t.Errorf("error after the watch expired = %v", err)
				}
			}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rela := &fakeRela{title: "one"}
			w := &fakeWatch{rounds: make(chan struct{}), end: make(chan error, 1)}
			p := newTestProvider(t, rela, w)
			ctx, cancel := context.WithCancel(withSlot(context.Background(), newSlot()))
			defer cancel()
			first, err := p.Page(ctx, path, manifest.Caps{})
			if err != nil || title(t, first) != "one" {
				t.Fatalf("first page = %+v %v", first, err)
			}
			started := make(chan []string, 1)
			go func() {
				topics, err := p.Topics(ctx, path)
				if err != nil {
					t.Errorf("Topics = %v", err)
				}
				started <- topics
			}()
			w.rounds <- struct{}{}
			topics := <-started
			if len(topics) != 1 || len(w.subs) != 1 || w.subs[0].Path != "/api/v1/tickets/TKT-1" {
				t.Fatalf("topics %v, subs %+v", topics, w.subs)
			}
			if again, err := p.Page(ctx, path, manifest.Caps{}); err != nil || again.Position != first.Position {
				t.Fatalf("page after an unchanged round = %+v %v, want the first", again, err)
			}
			tc.after(rela, w)
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				page, err := p.Page(ctx, path, manifest.Caps{})
				if err != nil || page.Position != first.Position {
					tc.check(t, page, err)
					return
				}
				time.Sleep(time.Millisecond)
			}
			t.Fatal("the stream saw no change")
		})
	}
}

// Topics ends a stream with nothing to watch with ErrStatic: a page
// without live data, an as_of page and a watch refused for a caller
// without a named user. Any other refusal or failure fails the stream.
func TestTopics_WatchStart(t *testing.T) {
	tests := []struct {
		name, path string
		end        error
		static     bool
	}{
		{"stub", "/search", nil, true},
		{"as_of", "/entity/ticket/TKT-1?as_of=2026-01-01", nil, true},
		{"anonymous", "/entity/ticket/TKT-1", uihost.ErrWatchAnonymous, true},
		{"refused", "/entity/ticket/TKT-1", fmt.Errorf("%w: too many", uihost.ErrWatchRefused), false},
		{"broken", "/entity/ticket/TKT-1", errors.New("broken"), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := &fakeWatch{rounds: make(chan struct{}), end: make(chan error, 1)}
			w.end <- tc.end
			p := newTestProvider(t, &fakeRela{title: "one"}, w)
			ctx := withSlot(context.Background(), newSlot())
			if _, err := p.Page(ctx, tc.path, manifest.Caps{}); err != nil {
				t.Fatal(err)
			}
			topics, err := p.Topics(ctx, tc.path)
			if got := errors.Is(err, server.ErrStatic); got != tc.static || err == nil || topics != nil {
				t.Fatalf("Topics = %v %v, want static %t", topics, err, tc.static)
			}
		})
	}
	p := newTestProvider(t, &fakeRela{title: "one"}, &fakeWatch{})
	for name, ctx := range map[string]context.Context{
		"outside a stream":      context.Background(),
		"before the first page": withSlot(context.Background(), newSlot()),
	} {
		if topics, err := p.Topics(ctx, "/x"); topics != nil || err == nil || errors.Is(err, server.ErrStatic) {
			t.Errorf("Topics %s = %v %v, want an error", name, topics, err)
		}
	}
}

// A write that lands between the first page and the stream's subscription
// reaches the client: the watch's first round rebuilds the page after its
// baseline, and the binding checks the slot again once it subscribed.
func TestStream_WriteBeforeSubscribe(t *testing.T) {
	rela := &fakeRela{title: "one"}
	w := &firstRoundWatch{before: func() { rela.set("two", nil) }}
	hub := &server.Hub{}
	p := newTestProviderWith(t, rela, w.watch, hub)
	binding, err := server.Handler(p, server.Options{Hub: hub, Heartbeat: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		guard(binding, newStreamLimits(1, 1), ctxKey, time.Second).
			ServeHTTP(rw, r.WithContext(context.WithValue(r.Context(), userKey{}, "alice")))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		srv.URL+Prefix+"/stream?path="+url.QueryEscape("/entity/ticket/TKT-1"), http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	frames := sseFrames(t, res.Body, 2)
	page, err := halyard.ApplyFrame(frames[0].Page, frames[1])
	if err != nil || title(t, frames[0].Page) != "one" || title(t, page) != "two" {
		t.Fatalf("frames %+v %+v (%v), want the page with one, then a frame to two", frames[0], frames[1], err)
	}
}

// firstRoundWatch calls before once the baseline is taken, then runs the
// first round, as Host.Watch does, and holds until ctx ends.
type firstRoundWatch struct{ before func() }

func (w *firstRoundWatch) watch(ctx context.Context, _ []uihost.LiveSub,
	round func(context.Context, []string)) error {
	w.before()
	round(ctx, []string{"entity"})
	<-ctx.Done()
	return nil
}

func sseFrames(t *testing.T, body io.Reader, n int) []*halyard.Frame {
	t.Helper()
	var out []*halyard.Frame
	sc := bufio.NewScanner(body)
	for len(out) < n && sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var f halyard.Frame
		if err := json.Unmarshal([]byte(data), &f); err != nil {
			t.Fatal(err)
		}
		out = append(out, &f)
	}
	if len(out) < n {
		t.Fatalf("stream sent %d frames, want %d: %v", len(out), n, sc.Err())
	}
	return out
}

func title(t *testing.T, p *halyard.Page) string {
	t.Helper()
	e, _, ok := baseline.DecodeEntryV1(p.Blocks[0].Props)
	if !ok {
		t.Fatalf("block %+v is not an entry", p.Blocks[0])
	}
	for _, f := range e.Fields {
		if f.Label == "title" {
			return f.Value
		}
	}
	return ""
}

func TestProvider_SubmitOnGonePage(t *testing.T) {
	rela := &fakeRela{title: "one", err: &source.APIError{Status: http.StatusNotFound}}
	p := newTestProvider(t, rela, &fakeWatch{})
	for _, path := range []string{"/entity/ticket/TKT-1", "bad path"} {
		out, err := p.Submit(context.Background(), &halyard.Submit{Path: path, Action: "set:title", Subject: "entity"},
			manifest.Caps{})
		if err != nil || out.Outcome != halyard.Refused || out.Refused[0].Code != halyard.CodeNotFound ||
			out.Frame == nil || out.Frame.Gone == nil {

			t.Errorf("submit on %q = %+v %v, want refused not_found with a gone frame", path, out, err)
		}
	}
	rela.set("", &source.APIError{Status: http.StatusForbidden})
	out, err := p.Submit(context.Background(), &halyard.Submit{Path: "/entity/ticket/TKT-1", Action: "x"}, manifest.Caps{})
	if err != nil || out.Refused[0].Code != halyard.CodeForbidden {
		t.Errorf("submit on a forbidden page = %+v %v", out, err)
	}
	if s, err := p.Shell(context.Background()); err != nil || s.Title != "rela" || len(s.Nav) != 2 {
		t.Errorf("Shell = %+v %v", s, err)
	}
}

func TestNew(t *testing.T) {
	if _, err := New(uihost.Host{}); err == nil {
		t.Fatal("New(empty Host) = nil error")
	}
	if _, err := newProvider(nil, nil, liveBridge{}); err == nil {
		t.Fatal("newProvider(nil) = nil error")
	}
	host := uihost.Host{
		API:       http.DefaultTransport,
		State:     func() uihost.Snapshot { return uihost.Snapshot{} },
		Watch:     func(context.Context, []uihost.LiveSub, func(context.Context, []string)) error { return nil },
		StreamKey: ctxKey,
	}
	noKey := host
	noKey.StreamKey = nil
	if _, err := New(noKey); err == nil {
		t.Fatal("New(Host without StreamKey) = nil error")
	}
	ui, err := New(host)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	ui.Mount(mux)
	ui.MountAPI(mux)
	if js, css := ui.EditorBundle(); js != nil || css != nil {
		t.Error("EditorBundle is not empty")
	}
	for path, want := range map[string]int{"/": http.StatusOK, "/x": http.StatusNotFound} {
		rec := httptest.NewRecorder()
		ui.Root().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))
		if rec.Code != want {
			t.Errorf("Root %s = %d, want %d", path, rec.Code, want)
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, Prefix+"/catalog", http.NoBody))
	if rec.Code != http.StatusOK {
		t.Errorf("catalog = %d", rec.Code)
	}
	if Builder()(host) == nil {
		t.Error("Builder built nil")
	}
}
