package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// loopbackUI calls Host.API from a Mount route (/static/loop) and from a
// MountAPI route (/api/v1/_loop). Both fetch the path in the query and
// answer with what the loopback returned.
type loopbackUI struct {
	recordingUI
}

func (u *loopbackUI) Mount(mux *http.ServeMux) {
	mux.HandleFunc("/static/loop", u.serve)
}

func (u *loopbackUI) MountAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/_loop", u.serve)
}

func (u *loopbackUI) serve(w http.ResponseWriter, r *http.Request) {
	code, body, err := loopGet(r.Context(), u.host, r.URL.Query().Get("path"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusTeapot)
		return
	}
	w.WriteHeader(code)
	_, _ = w.Write(body)
}

// loopGet fetches path through host.API with ctx.
func loopGet(ctx context.Context, host UIHost, path string) (code int, body []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://rela"+path, http.NoBody)
	if err != nil {
		return 0, nil, err
	}
	res, err := host.API.RoundTrip(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	body, err = io.ReadAll(res.Body)
	return res.StatusCode, body, err
}

func newLoopbackRouter(app *App) (http.Handler, *loopbackUI) {
	ui := &loopbackUI{}
	router := app.NewRouter(WithUI(func(h UIHost) UI { ui.host = h; return ui }))
	return router, ui
}

func serveGet(h http.Handler, path string, hdr http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, http.NoBody)
	maps.Copy(req.Header, hdr)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func loopPath(via, path string) string {
	return via + "?path=" + url.QueryEscape(path)
}

// aliceReadsTickets is an app where alice, named by the test user header,
// may read tickets and not documents.
func aliceReadsTickets(t *testing.T) *App {
	t.Helper()
	app := newTestAppV1(t)
	seedEntity(app, &entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "t"}})
	seedEntity(app, &entity.Entity{ID: "DOC-001", Type: "document", Properties: map[string]any{"title": "d"}})
	setTestACL(t, app, mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"ticket"}}},
		Assignments: map[string]string{"alice": "viewer"},
	}, app.store))
	app.SetPrincipalResolver(func(r *http.Request) principal.Principal {
		user := r.Header.Get(testUserHeader)
		if user == "" {
			user = principal.Unknown
		}
		return principal.Principal{User: user, Tool: principal.ToolDataEntry}
	})
	return app
}

// AC1: a MountAPI handler gets through Host.API what the same GET gives its
// caller, so the caller's grants and nothing more.
func TestUILoopback_ServesCallerGrants(t *testing.T) {
	app := aliceReadsTickets(t)
	router, _ := newLoopbackRouter(app)
	for _, path := range []string{"/api/v1/tickets", "/api/v1/tickets/TKT-001", "/api/v1/documents/DOC-001"} {
		direct := serveGet(router, path, as("alice"))
		looped := serveGet(router, loopPath("/api/v1/_loop", path), as("alice"))
		if looped.Code != direct.Code || looped.Body.String() != direct.Body.String() {
			t.Errorf("%s through the loopback = %d %s, want the direct answer %d %s",
				path, looped.Code, looped.Body, direct.Code, direct.Body)
		}
	}
	if rec := serveGet(router, loopPath("/api/v1/_loop", "/api/v1/documents/DOC-001"), as("alice")); rec.Code != http.StatusNotFound {
		t.Errorf("hidden document through the loopback = %d, want 404", rec.Code)
	}
	if rec := serveGet(router, loopPath("/api/v1/_loop", "/api/v1/tickets"), as("alice")); !strings.Contains(rec.Body.String(), "TKT-001") {
		t.Errorf("ticket list through the loopback = %s, want TKT-001", rec.Body)
	}
}

// AC2: a context that did not pass the /api/ edge is refused, whatever
// identity mode the server runs in and whatever credential the outer
// request carried.
func TestUILoopback_RefusesOuterMuxCallers(t *testing.T) {
	modes := []struct {
		name  string
		setup func(t *testing.T) *App
		hdr   http.Header
	}{
		{name: "header resolver", setup: aliceReadsTickets, hdr: as("alice")},
		{name: "jwt gate", setup: func(t *testing.T) *App {
			t.Helper()
			app := aliceReadsTickets(t)
			if err := app.SetJWTGate(JWTGateConfig{
				Verifier:   gateVerifier{validToken: "good.jwt.token", subject: "alice"},
				HeaderName: "X-Auth-Assertion",
			}); err != nil {
				t.Fatal(err)
			}
			return app
		}, hdr: http.Header{"X-Auth-Assertion": {"good.jwt.token"}}},
		{name: "open acl", setup: func(t *testing.T) *App {
			t.Helper()
			app := newTestAppV1(t)
			seedEntity(app, &entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "t"}})
			return app
		}},
	}
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			app := m.setup(t)
			router, ui := newLoopbackRouter(app)
			rec := serveGet(router, loopPath("/static/loop", "/api/v1/tickets/TKT-001"), m.hdr)
			if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "api_edge_required") {
				t.Errorf("Host.API from a Mount handler = %d %s, want 401 api_edge_required", rec.Code, rec.Body)
			}
			code, body, err := loopGet(context.Background(), ui.host, "/api/v1/tickets/TKT-001")
			if err != nil || code != http.StatusUnauthorized {
				t.Errorf("Host.API with a background context = %d %s %v, want 401", code, body, err)
			}
		})
	}
}

// AC2, AC3: requireAPIEdge runs nothing below it without a fresh mark,
// and lets a write through only from a context whose edge request wrote.
func TestRequireAPIEdge(t *testing.T) {
	now := time.Now()
	bg := context.Background()
	tests := []struct {
		name   string
		method string
		ctx    func() context.Context
		want   int
	}{
		{"no mark", http.MethodGet, func() context.Context { return bg }, http.StatusUnauthorized},
		{"stale mark", http.MethodGet, func() context.Context {
			return withAPIEdge(bg, now.Add(-2*time.Minute), false)
		}, http.StatusUnauthorized},
		{"expired credential", http.MethodGet, func() context.Context {
			return withCredentialExpiry(withAPIEdge(bg, now, false), now.Add(-time.Second))
		}, http.StatusUnauthorized},
		{"fresh mark", http.MethodGet, func() context.Context { return withAPIEdge(bg, now, false) }, http.StatusOK},
		{"write from a read", http.MethodPost, func() context.Context {
			return withAPIEdge(bg, now, false)
		}, http.StatusMethodNotAllowed},
		{"write from a write", http.MethodPatch, func() context.Context {
			return withAPIEdge(bg, now, true)
		}, http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ran := false
			h := requireAPIEdge(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, "/api/v1/tickets", http.NoBody).WithContext(tc.ctx()))
			if rec.Code != tc.want || ran != (tc.want == http.StatusOK) {
				t.Errorf("%s = %d, handler ran %t; want %d", tc.method, rec.Code, ran, tc.want)
			}
		})
	}
}

// AC3: the stale mark is refused through the real loopback too, and a
// fresh mark alone names nobody, so a declarative ACL refuses it (500
// unstamped principal: it fails closed).
func TestUILoopback_RefusesStaleMark(t *testing.T) {
	app := newTestAppV1(t)
	seedEntity(app, &entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "t"}})
	_, ui := newLoopbackRouter(app)
	ctx := withAPIEdge(context.Background(), time.Now().Add(-2*time.Minute), false)
	if code, _, err := loopGet(ctx, ui.host, "/api/v1/tickets/TKT-001"); err != nil || code != http.StatusUnauthorized {
		t.Errorf("stale mark = %d %v, want 401", code, err)
	}
	fresh := withAPIEdge(context.Background(), time.Now(), false)
	if code, _, err := loopGet(fresh, ui.host, "/api/v1/tickets/TKT-001"); err != nil || code != http.StatusOK {
		t.Errorf("fresh mark, open ACL = %d %v, want 200", code, err)
	}

	_, declared := newLoopbackRouter(aliceReadsTickets(t))
	if code, body, err := loopGet(fresh, declared.host, "/api/v1/tickets/TKT-001"); err != nil || code < 400 {
		t.Errorf("fresh mark without a principal, declarative ACL = %d %s %v, want a refusal", code, body, err)
	}
}

// AC4: the loopback serves the v1 and UI routes only.
func TestUILoopback_Routes(t *testing.T) {
	app := aliceReadsTickets(t)
	router, _ := newLoopbackRouter(app)
	for _, path := range []string{"/api/v1/_events", "/api/v1/_loop", "/static/loop", "/api/halyard/x"} {
		if rec := serveGet(router, loopPath("/api/v1/_loop", path), as("alice")); rec.Code != http.StatusNotFound {
			t.Errorf("%s through the loopback = %d %s, want 404", path, rec.Code, rec.Body)
		}
	}
	if rec := serveGet(router, loopPath("/api/v1/_loop", "/api/v1/_sidebar"), as("alice")); rec.Code != http.StatusOK {
		t.Errorf("_sidebar through the loopback = %d %s, want 200", rec.Code, rec.Body)
	}
}

// AC5: an answer over the cap is an error, not a cut-off body.
func TestUILoopback_BodyCap(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 1<<20)
	l := &uiLoopback{handler: func() http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			for range loopbackMaxBody/len(big) + 1 {
				if _, err := w.Write(big); err != nil {
					return
				}
			}
		})
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tickets", http.NoBody)
	res, err := l.RoundTrip(req)
	if !errors.Is(err, errLoopbackTooLarge) {
		if res != nil {
			_ = res.Body.Close()
		}
		t.Fatalf("RoundTrip over the cap = %v, want errLoopbackTooLarge", err)
	}
}

// A panicking handler is an error, not a crash; a finished answer is
// returned even when the caller's context ended meanwhile.
func TestUILoopback_PanicAndCancel(t *testing.T) {
	panics := &uiLoopback{handler: func() http.Handler {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	}}
	res, err := panics.RoundTrip(httptest.NewRequest(http.MethodGet, "/api/v1/tickets", http.NoBody))
	if !errors.Is(err, errLoopbackPanic) {
		if res != nil {
			_ = res.Body.Close()
		}
		t.Fatalf("RoundTrip over a panic = %v, want errLoopbackPanic", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	answers := &uiLoopback{handler: func() http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			cancel()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			w.Header().Set("X-Late", "1")
			_, _ = fmt.Fprint(w, "{}")
		})
	}}
	res, err = answers.RoundTrip(httptest.NewRequest(http.MethodPost, "/api/v1/tickets", http.NoBody).WithContext(ctx))
	if err != nil {
		t.Fatalf("RoundTrip of a finished write = %v, want its answer", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated || res.Header.Get("X-Late") != "" {
		t.Errorf("answer = %d %v, want 201 without headers set after WriteHeader", res.StatusCode, res.Header)
	}
}
