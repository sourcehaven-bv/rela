package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/baseline"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/halyardui"
	"github.com/Sourcehaven-BV/rela/internal/halyardui/source"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// halyardRouter is app's router with the Halyard UI. host is the Host the
// UI got, for tests that call Host.API themselves.
func halyardRouter(app *App) (router http.Handler, host *UIHost) {
	host = new(UIHost)
	router = app.NewRouter(WithUI(func(h UIHost) UI {
		*host = h
		return halyardui.Builder()(h)
	}))
	return router, host
}

func halyardPage(h http.Handler, path, caps string, hdr http.Header) *httptest.ResponseRecorder {
	q := url.Values{"path": {path}}
	if caps != "" {
		q.Set("caps", caps)
	}
	return serveGet(h, halyardui.Prefix+"/page?"+q.Encode(), hdr)
}

func halyardSubmit(t *testing.T, h http.Handler, s halyard.Submit, hdr http.Header) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, halyardui.Prefix+"/submit", bytes.NewReader(b))
	maps.Copy(req.Header, hdr)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodePage(t *testing.T, rec *httptest.ResponseRecorder) *halyard.Page {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("page = %d %s, want 200", rec.Code, rec.Body)
	}
	var p halyard.Page
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return &p
}

func decodeOutcome(t *testing.T, rec *httptest.ResponseRecorder) *halyard.Outcome {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("submit = %d %s, want 200", rec.Code, rec.Body)
	}
	var o halyard.Outcome
	if err := json.Unmarshal(rec.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	return &o
}

// entryTitle returns the value of the title field of the entity block.
func entryTitle(t *testing.T, p *halyard.Page) string {
	t.Helper()
	for _, b := range p.Blocks {
		if b.ID != "entity" {
			continue
		}
		e, _, ok := baseline.DecodeEntryV1(b.Props)
		if !ok {
			t.Fatalf("entity block props %v do not decode as entry@1", b.Props)
		}
		for _, f := range e.Fields {
			if f.Label == "title" {
				return f.Value
			}
		}
	}
	t.Fatalf("no title field on %+v", p.Blocks)
	return ""
}

// identityModes are the two ways a request names its principal: the test
// header resolver and the JWT gate. Each sets up app so that alice reads
// tickets and not documents.
var identityModes = []struct {
	name  string
	setup func(t *testing.T) *App
	alice http.Header
}{
	{name: "header", setup: aliceReadsTickets, alice: as("alice")},
	{name: "jwt", setup: func(t *testing.T) *App {
		t.Helper()
		app := aliceReadsTickets(t)
		if err := app.SetJWTGate(JWTGateConfig{
			Verifier:   gateVerifier{validToken: "good.jwt.token", subject: "alice"},
			HeaderName: "X-Auth-Assertion",
		}); err != nil {
			t.Fatal(err)
		}
		return app
	}, alice: http.Header{"X-Auth-Assertion": {"good.jwt.token"}}},
}

// A hidden entity answers exactly as a missing one, on a page and on a
// submit, in both identity modes.
func TestHalyard_HiddenEntityIsUniformNotFound(t *testing.T) {
	for _, m := range identityModes {
		t.Run(m.name, func(t *testing.T) {
			router, _ := halyardRouter(m.setup(t))
			if p := decodePage(t, halyardPage(router, "/entity/ticket/TKT-001", "", m.alice)); entryTitle(t, p) != "t" {
				t.Fatalf("visible ticket page = %+v", p)
			}
			hidden := halyardPage(router, "/entity/document/DOC-001", "", m.alice)
			for _, path := range []string{"/entity/document/DOC-404", "/entity/nosuchtype/DOC-001", "/no/such/page"} {
				missing := halyardPage(router, path, "", m.alice)
				if hidden.Code != http.StatusNotFound || hidden.Code != missing.Code || hidden.Body.String() != missing.Body.String() {
					t.Errorf("hidden = %d %s, %s = %d %s; want the same 404", hidden.Code, hidden.Body, path, missing.Code, missing.Body)
				}
			}
			submit := func(path string) string {
				return halyardSubmit(t, router, halyard.Submit{Path: path, Action: "set:title", Subject: "entity",
					Field: "title", Values: map[string]any{"value": "x"}}, m.alice).Body.String()
			}
			if h, miss := submit("/entity/document/DOC-001"), submit("/entity/document/DOC-404"); h != miss ||
				!strings.Contains(h, halyard.CodeNotFound) {

				t.Errorf("submit on hidden = %s, on missing = %s; want the same not_found", h, miss)
			}
		})
	}
}

// Host.API refuses a context that did not pass the /api/ edge, so the
// Halyard source cannot write without one.
func TestHalyard_WriteWithoutEdgeIsRefused(t *testing.T) {
	app := newTestAppV1(t)
	seedEntity(app, ticket1("before"))
	_, host := halyardRouter(app)
	src, err := source.New(host.API)
	if err != nil {
		t.Fatal(err)
	}
	_, err = src.PatchEntity(context.Background(), "tickets", "TKT-1", source.Patch{Properties: map[string]string{"title": "after"}})
	if p := source.AsAPIError(err); p == nil || p.Status != http.StatusUnauthorized {
		t.Fatalf("PatchEntity without an edge = %v, want a 401 problem", err)
	}
	got, err := app.store.GetEntity(t.Context(), entity.Ref{ID: "TKT-1", Face: ""})
	if err != nil || got.Properties["title"] != "before" {
		t.Fatalf("TKT-1 = %+v %v, want the title unchanged", got, err)
	}
}

// caps keep a page to the types the client renders; a malformed value is a
// 400 that does not echo it.
func TestHalyard_Caps(t *testing.T) {
	app := newTestAppV1(t)
	seedEntity(app, ticket1("one"))
	router, _ := halyardRouter(app)
	tests := []struct {
		name string
		caps string
		want int
	}{
		{"none", "", http.StatusOK},
		{"unknown type", "board@1,chart@2", http.StatusOK},
		{"malformed", "<script>bad", http.StatusBadRequest},
		{"duplicate param", "", http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var rec *httptest.ResponseRecorder
			if tc.name == "duplicate param" {
				rec = serveGet(router, halyardui.Prefix+"/page?path=/entity/ticket/TKT-1&caps=a@1&caps=b@1", nil)
			} else {
				rec = halyardPage(router, "/entity/ticket/TKT-1", tc.caps, nil)
			}
			if rec.Code != tc.want {
				t.Fatalf("caps %q = %d %s, want %d", tc.caps, rec.Code, rec.Body, tc.want)
			}
			if tc.caps != "" && strings.Contains(rec.Body.String(), tc.caps) {
				t.Errorf("answer %s echoes the caps value", rec.Body)
			}
			if rec.Code != http.StatusOK {
				return
			}
			p := decodePage(t, rec)
			for _, b := range p.Blocks {
				if b.Type != baseline.TypeEntryV1 {
					t.Errorf("block %s has type %s outside the baseline", b.ID, b.Type)
				}
			}
			for _, mk := range p.Markup {
				if mk.Kind != baseline.TypeSectionV1 {
					t.Errorf("markup %s has kind %s outside the baseline", mk.ID, mk.Kind)
				}
			}
		})
	}
}

// A field action writes through PATCH with the version token as the
// precondition: a current token stores, a stale one is refused as stale
// with the field's path, and a soft condition comes back as a warning.
func TestHalyard_SubmitOutcomes(t *testing.T) {
	app := newTestAppV1(t)
	seedEntity(app, ticket1("one"))
	seedEntity(app, &entity.Entity{ID: "TKT-2", Type: "ticket", Properties: map[string]any{"status": "open"}})
	router, _ := halyardRouter(app)
	set := func(path, field, value, token string) *halyard.Outcome {
		t.Helper()
		s := halyard.Submit{Path: path, Action: "set:" + field, Subject: "entity", Field: field,
			Values: map[string]any{"value": value}}
		if token != "" {
			s.Preconditions = map[string]string{field: token}
		}
		return decodeOutcome(t, halyardSubmit(t, router, s, nil))
	}

	p := decodePage(t, halyardPage(router, "/entity/ticket/TKT-1", "", nil))
	token := p.Blocks[0].V["title"]
	if token == "" {
		t.Fatalf("entity block has no version token for title: %+v", p.Blocks[0])
	}
	if out := set("/entity/ticket/TKT-1", "title", "two", token); out.Outcome != halyard.Stored ||
		out.Frame == nil || out.Frame.Page == nil {

		t.Fatalf("submit with a current token = %+v, want stored with a frame", out)
	} else if entryTitle(t, out.Frame.Page) != "two" {
		t.Errorf("frame after the write = %+v, want title two", out.Frame.Page)
	}

	out := set("/entity/ticket/TKT-1", "title", "three", token)
	if out.Outcome != halyard.Refused || len(out.Refused) != 1 || out.Refused[0].Code != halyard.CodeStale ||
		out.Refused[0].Path != "/fields/title" || out.Refused[0].Subject != "entity" {

		t.Fatalf("submit with a stale token = %+v, want refused stale on /fields/title", out)
	}

	p2 := decodePage(t, halyardPage(router, "/entity/ticket/TKT-2", "", nil))
	out = set("/entity/ticket/TKT-2", "status", "done", p2.Blocks[0].V["status"])
	if out.Outcome != halyard.Stored || len(out.Warnings) == 0 {
		t.Fatalf("submit on a ticket without a title = %+v, want stored with a warning", out)
	}
	if w := out.Warnings[0]; w.Path != "/fields/title" || w.Subject != "entity" || w.Code == "" {
		t.Errorf("warning = %+v, want one on /fields/title of entity", w)
	}

	if out := set("/entity/ticket/TKT-1", "nosuchfield", "x", ""); out.Outcome != halyard.Refused ||
		out.Refused[0].Code != halyard.CodeUnknownAction {

		t.Errorf("submit of an action not on the page = %+v, want unknown_action", out)
	}
}

// A submit on a field whose version the page carried is refused as stale
// when it lacks the token, and nothing is written.
func TestHalyard_SubmitWithoutTokenIsStale(t *testing.T) {
	app := newTestAppV1(t)
	seedEntity(app, ticket1("one"))
	router, _ := halyardRouter(app)
	if p := decodePage(t, halyardPage(router, "/entity/ticket/TKT-1", "", nil)); p.Blocks[0].V["title"] == "" {
		t.Fatalf("entity block has no version token for title: %+v", p.Blocks[0])
	}
	out := decodeOutcome(t, halyardSubmit(t, router, halyard.Submit{Path: "/entity/ticket/TKT-1", Action: "set:title",
		Subject: "entity", Field: "title", Values: map[string]any{"value": "two"}}, nil))
	if out.Outcome != halyard.Refused || out.Refused[0].Code != halyard.CodeStale || out.Refused[0].Path != "/fields/title" {
		t.Fatalf("submit without the token = %+v, want refused stale on /fields/title", out)
	}
	got, err := app.store.GetEntity(t.Context(), entity.Ref{ID: "TKT-1", Face: ""})
	if err != nil || got.Properties["title"] != "one" {
		t.Fatalf("TKT-1 = %+v %v, want the title unchanged", got, err)
	}
}

// A page offers set: only for string-valued properties, because the
// action submits the text as typed: an integer keeps its type.
func TestHalyard_NoSetForTypedProperties(t *testing.T) {
	app := newTestAppV1(t)
	seedEntity(app, &entity.Entity{ID: "TKT-1", Type: "ticket", Properties: map[string]any{"title": "t", "points": 3}})
	router, _ := halyardRouter(app)
	p := decodePage(t, halyardPage(router, "/entity/ticket/TKT-1", "", nil))
	if got := p.Classes["entity"].Edit; !slices.Equal(got, []string{"title"}) {
		t.Fatalf("editable fields = %v, want title only", got)
	}
	out := decodeOutcome(t, halyardSubmit(t, router, halyard.Submit{Path: "/entity/ticket/TKT-1", Action: "set:points",
		Subject: "entity", Field: "points", Values: map[string]any{"value": "4"}}, nil))
	if out.Outcome != halyard.Refused || out.Refused[0].Code != halyard.CodeUnknownAction {
		t.Fatalf("submit on an integer = %+v, want unknown_action", out)
	}
}

// A reader without update rights gets no field actions, and a submit of
// one is refused without a write.
func TestHalyard_ReadOnlyUserCannotWrite(t *testing.T) {
	app := aliceReadsTickets(t)
	router, _ := halyardRouter(app)
	p := decodePage(t, halyardPage(router, "/entity/ticket/TKT-001", "", as("alice")))
	if len(p.Actions) != 0 || p.Blocks[0].Class != "" {
		t.Fatalf("read-only page = %+v, want no actions and no class", p)
	}
	out := decodeOutcome(t, halyardSubmit(t, router, halyard.Submit{Path: "/entity/ticket/TKT-001", Action: "set:title",
		Subject: "entity", Field: "title", Values: map[string]any{"value": "x"}}, as("alice")))
	if out.Outcome != halyard.Refused || out.Refused[0].Code != halyard.CodeUnknownAction {
		t.Fatalf("submit by a reader = %+v, want unknown_action", out)
	}
	got, err := app.store.GetEntity(t.Context(), entity.Ref{ID: "TKT-001", Face: ""})
	if err != nil || got.Properties["title"] != "t" {
		t.Fatalf("TKT-001 = %+v %v, want the title unchanged", got, err)
	}
}

// A browser submit from another origin is refused with 403 before the
// provider runs, and nothing is written.
func TestHalyard_CrossOriginSubmitIsForbidden(t *testing.T) {
	app := newSecuredTestApp(t)
	router, _ := halyardRouter(app)
	for name, origin := range map[string]string{"cross-origin": "https://evil.example", "no origin": ""} {
		req := httptest.NewRequest(http.MethodPost, halyardui.Prefix+"/submit", strings.NewReader(
			`{"path":"/entity/ticket/TKT-001","action":"set:title","subject":"entity","field":"title","values":{"value":"x"}}`))
		req.Host = "127.0.0.1:8080"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Cookie", "session=abc")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "origin") {
			t.Errorf("%s submit = %d %s, want 403", name, rec.Code, rec.Body)
		}
	}
	got, err := app.store.GetEntity(t.Context(), entity.Ref{ID: "TKT-001", Face: ""})
	if err != nil || got.Properties["title"] == "x" {
		t.Fatalf("TKT-001 = %+v %v, want the title unchanged", got, err)
	}
}

// A submit that is not JSON is refused before the provider runs.
func TestHalyard_SubmitNeedsJSON(t *testing.T) {
	router, _ := halyardRouter(newTestAppV1(t))
	req := httptest.NewRequest(http.MethodPost, halyardui.Prefix+"/submit",
		strings.NewReader(`{"path":"/search","action":"x"}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain submit = %d %s, want 415", rec.Code, rec.Body)
	}
}

// A write through the Halyard UI is audited with the halyard tool, in
// both identity modes; a request elsewhere keeps the data-entry tool.
func TestHalyard_AuditToolIsHalyard(t *testing.T) {
	tests := []struct {
		name string
		jwt  bool
		hdr  http.Header
	}{
		{"header", false, as("alice")},
		{"jwt", true, http.Header{"X-Auth-Assertion": {"good.jwt.token"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sink := audit.NewMemory()
			app := buildAppWithACLAndAudit(t, acl.NopACL{}, sink)
			seedEntity(app, &entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "t"}})
			app.SetPrincipalResolver(func(r *http.Request) principal.Principal {
				return principal.Principal{User: r.Header.Get(testUserHeader), Tool: principal.ToolDataEntry}
			})
			if tc.jwt {
				if err := app.SetJWTGate(JWTGateConfig{
					Verifier:   gateVerifier{validToken: "good.jwt.token", subject: "alice"},
					HeaderName: "X-Auth-Assertion",
				}); err != nil {
					t.Fatal(err)
				}
			}
			router, _ := halyardRouter(app)
			p := decodePage(t, halyardPage(router, "/entity/ticket/TKT-001", "", tc.hdr))
			out := decodeOutcome(t, halyardSubmit(t, router, halyard.Submit{Path: "/entity/ticket/TKT-001",
				Action: "set:title", Subject: "entity", Field: "title", Values: map[string]any{"value": "new"},
				Preconditions: map[string]string{"title": p.Blocks[0].V["title"]}}, tc.hdr))
			if out.Outcome != halyard.Stored {
				t.Fatalf("submit = %+v, want stored", out)
			}
			var tools []string
			for _, r := range sink.Records() {
				tools = append(tools, r.Principal.User+"/"+r.Principal.Tool)
			}
			if !slices.Contains(tools, "alice/"+principal.ToolHalyard) || slices.Contains(tools, "alice/"+principal.ToolDataEntry) {
				t.Fatalf("audit principals = %v, want alice/%s only", tools, principal.ToolHalyard)
			}
		})
	}
	if toolForPath(halyardui.Prefix+"/page") != principal.ToolHalyard || toolForPath("/api/halyardish") != principal.ToolDataEntry {
		t.Error("toolForPath does not single out the Halyard prefix")
	}
}

// Every lens path of the route table answers a stub page for a configured
// entry and the uniform 404 for an unknown one.
func TestHalyard_LensStubs(t *testing.T) {
	app := newTestAppV1(t)
	snap := *app.State()
	cfg := *snap.Cfg
	cfg.Lists = map[string]dataentryconfig.List{"open": {EntityType: "ticket", Title: "Open tickets"}}
	cfg.Kanbans = map[string]dataentryconfig.Kanban{"board": {EntityType: "ticket", Title: "Board"}}
	snap.Cfg = &cfg
	app.schema.Publish(&snap)
	router, _ := halyardRouter(app)
	for _, path := range []string{"/list/open", "/kanban/board", "/dashboard", "/search", "/s/team/list/open"} {
		if p := decodePage(t, halyardPage(router, path, "", nil)); p.Title == "" || len(p.Blocks) != 1 {
			t.Errorf("%s = %+v, want a titled stub", path, p)
		}
	}
	for _, path := range []string{"/list/nope", "/kanban/nope", "/gantt/x", "/calendar/x", "/grid/x", "/sankey/x",
		"/form/x", "/form/x/TKT-1", "/dashboard/x", "/document/x", "/document/x/TKT-1", "/p/x", "/p/x/tab",
		"/list/../list/open", "/list//open"} {
		if rec := halyardPage(router, path, "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d %s, want 404", path, rec.Code, rec.Body)
		}
	}
	rec := serveGet(router, halyardui.Prefix+"/shell", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/list/open") {
		t.Errorf("shell = %d %s, want a nav entry for the list", rec.Code, rec.Body)
	}
}

// A write sends a frame on an open stream of the entity's page, and the
// frame carries the new value.
func TestHalyard_StreamFrameAfterWrite(t *testing.T) {
	ui := halyardui.Builder()
	env := newLiveEnvFor(t, newTestAppV1(t), func(app *App) { seedEntity(app, ticket1("one")) }, WithUI(ui))
	c := openStream(t, env.srv, halyardui.Prefix+"/stream?path="+url.QueryEscape("/entity/ticket/TKT-1"), as("alice"))
	first := nextHalyardFrame(t, c)
	if first.Page == nil || entryTitle(t, first.Page) != "one" {
		t.Fatalf("first frame = %+v, want the page with title one", first)
	}
	env.waitConns(t, 1)
	update(t, env.app, ticket1("two"))
	f := nextHalyardFrame(t, c)
	page, err := halyard.ApplyFrame(first.Page, f)
	if err != nil {
		t.Fatalf("frame %+v does not apply: %v", f, err)
	}
	if entryTitle(t, page) != "two" || f.Position == first.Position {
		t.Fatalf("after the write the page = %+v, want title two at a new position", page)
	}
}

// A stream with nothing to watch ends with 204: a page without live data,
// and an entity page for a caller without a named user. The fs backend
// cannot read as_of; TestTopics_WatchStart covers that case.
func TestHalyard_StaticStreamsEnd(t *testing.T) {
	env := newLiveEnvFor(t, newTestAppV1(t), func(app *App) { seedEntity(app, ticket1("one")) },
		WithUI(halyardui.Builder()))
	for name, tc := range map[string]struct {
		path string
		hdr  http.Header
	}{
		"stub": {"/search", as("alice")},
	} {
		res := getStream(t, env.srv, tc.path, tc.hdr)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			t.Errorf("%s stream = %d, want 204", name, res.StatusCode)
		}
	}
	path := halyardui.Prefix + "/stream?path=" + url.QueryEscape("/entity/ticket/TKT-1")
	if f := nextHalyardFrame(t, openStream(t, env.srv, path, nil)); f.Page == nil {
		t.Fatalf("anonymous first frame = %+v, want a live page (TKT-PEYOV7K)", f)
	}
}

// One principal holds at most eight streams; another principal still gets
// one, and the ninth of the first is a 429 with a problem body.
func TestHalyard_StreamCapPerPrincipal(t *testing.T) {
	env := newLiveEnvFor(t, newTestAppV1(t), func(app *App) { seedEntity(app, ticket1("one")) },
		WithUI(halyardui.Builder()))
	path := halyardui.Prefix + "/stream?path=" + url.QueryEscape("/entity/ticket/TKT-1")
	for range 8 {
		if f := nextHalyardFrame(t, openStream(t, env.srv, path, as("alice"))); f.Page == nil {
			t.Fatalf("first frame = %+v, want a page", f)
		}
	}
	res := getStream(t, env.srv, "/entity/ticket/TKT-1", as("alice"))
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(body), halyard.CodeUnavailable) {
		t.Fatalf("ninth stream of alice = %d %s, want 429 with a problem", res.StatusCode, body)
	}
	if f := nextHalyardFrame(t, openStream(t, env.srv, path, as("bob"))); f.Page == nil {
		t.Fatalf("bob's first frame = %+v, want a page", f)
	}
}

func getStream(t *testing.T, srv *httptest.Server, path string, hdr http.Header) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
		srv.URL+halyardui.Prefix+"/stream?path="+url.QueryEscape(path), http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	maps.Copy(req.Header, hdr)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func nextHalyardFrame(t *testing.T, c *sseClient) *halyard.Frame {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case f, ok := <-c.frames:
			if !ok {
				t.Fatal("stream ended")
			}
			if f.event != "frame" {
				continue
			}
			var fr halyard.Frame
			if err := json.Unmarshal([]byte(f.data), &fr); err != nil {
				t.Fatal(err)
			}
			return &fr
		case <-deadline:
			t.Fatal(errors.New("no frame"))
		}
	}
}
