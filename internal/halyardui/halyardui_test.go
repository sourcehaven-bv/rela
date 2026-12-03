package halyardui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
	limit := newStreamLimit(1)
	var sawSlot bool
	var sawWriter http.ResponseWriter
	block := make(chan struct{})
	h := guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == Prefix+"/stream" {
			sawSlot, sawWriter = slotFrom(r.Context()) != nil, w
			if r.URL.Query().Get("hold") != "" {
				<-block
			}
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}), limit, time.Second)

	serve := func(method, path, ctype string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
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
		{"page", http.MethodGet, Prefix + "/page", "", http.StatusNoContent},
	}
	for _, tc := range tests {
		if rec := serve(tc.method, tc.path, tc.ctype); rec.Code != tc.want {
			t.Errorf("%s = %d %s, want %d", tc.name, rec.Code, rec.Body, tc.want)
		}
	}

	if rec := serve(http.MethodGet, Prefix+"/stream", ""); rec.Code != http.StatusOK || !sawSlot {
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

	done := make(chan struct{})
	go func() {
		defer close(done)
		serve(http.MethodGet, Prefix+"/stream?hold=1", "")
	}()
	deadline := time.Now().Add(2 * time.Second)
	for limit.open.Load() != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if rec := serve(http.MethodGet, Prefix+"/stream", ""); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("stream over the cap = %d, want 503", rec.Code)
	}
	close(block)
	<-done
	if limit.open.Load() != 0 {
		t.Errorf("open streams = %d after both ended, want 0", limit.open.Load())
	}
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
	return &v1.Schema{Entities: map[string]v1.EntityType{"ticket": {Plural: "tickets"}}}, nil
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
	router, err := pages.New(rela, rela)
	if err != nil {
		t.Fatal(err)
	}
	state := func() uihost.Snapshot {
		return uihost.Snapshot{APIConfig: func(*http.Request) v1.Config { return v1.Config{} }}
	}
	p, err := newProvider(state, router,
		liveBridge{watch: w.watch, hub: &server.Hub{}})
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
		{"expired", func(_ *fakeRela, w *fakeWatch) { w.end <- uihost.ErrWatchExpired },
			func(t *testing.T, _ *halyard.Page, err error) {
				t.Helper()
				if !errors.Is(err, uihost.ErrWatchExpired) || errors.Is(err, server.ErrNotFound) {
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

func TestTopics_WatchStart(t *testing.T) {
	w := &fakeWatch{rounds: make(chan struct{}), end: make(chan error, 1)}
	w.end <- uihost.ErrWatchRefused
	p := newTestProvider(t, &fakeRela{title: "one"}, w)
	ctx := withSlot(context.Background(), newSlot())
	if _, err := p.Page(ctx, "/entity/ticket/TKT-1", manifest.Caps{}); err != nil {
		t.Fatal(err)
	}
	if topics, err := p.Topics(ctx, "/entity/ticket/TKT-1"); err != nil || len(topics) != 1 {
		t.Fatalf("Topics after a refused watch = %v %v, want a stream without live updates", topics, err)
	}
	w.end <- errors.New("broken")
	failed := withSlot(context.Background(), newSlot())
	if _, err := p.Page(failed, "/entity/ticket/TKT-1", manifest.Caps{}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Topics(failed, "/entity/ticket/TKT-1"); err == nil {
		t.Fatal("Topics after a failed watch = nil error")
	}
	if topics, err := p.Topics(context.Background(), "/x"); topics != nil || err != nil {
		t.Errorf("Topics outside a stream = %v %v", topics, err)
	}
	stub := withSlot(context.Background(), newSlot())
	if _, err := p.Page(stub, "/search", manifest.Caps{}); err != nil {
		t.Fatal(err)
	}
	if topics, err := p.Topics(stub, "/search"); len(topics) != 1 || err != nil {
		t.Errorf("Topics of a page without live data = %v %v, want its own topic", topics, err)
	}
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
	ui, err := New(uihost.Host{
		API:   http.DefaultTransport,
		State: func() uihost.Snapshot { return uihost.Snapshot{} },
		Watch: func(context.Context, []uihost.LiveSub, func(context.Context, []string)) error { return nil },
	})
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
	if Builder()(uihost.Host{API: http.DefaultTransport, State: func() uihost.Snapshot { return uihost.Snapshot{} },
		Watch: func(context.Context, []uihost.LiveSub, func(context.Context, []string)) error { return nil }}) == nil {

		t.Error("Builder built nil")
	}
}
