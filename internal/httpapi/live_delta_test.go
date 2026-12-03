package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// frameKeys returns the keys of frames, in order.
func frameKeys(frames []liveFrame) []string {
	keys := make([]string, len(frames))
	for i, f := range frames {
		keys[i] = f.key
	}
	return keys
}

// deltaFrame is a decoded live:delta frame with each row reduced to its id
// and title.
type deltaFrame struct {
	Key    string            `json:"key"`
	Reset  bool              `json:"reset"`
	Status int               `json:"status"`
	Rows   []json.RawMessage `json:"rows"`
	Remove []string          `json:"remove"`
	Order  []string          `json:"order"`
	Head   json.RawMessage   `json:"head"`
}

func (f deltaFrame) titles(t *testing.T) map[string]string {
	t.Helper()
	out := make(map[string]string, len(f.Rows))
	for _, raw := range f.Rows {
		var row struct {
			ID         string         `json:"id"`
			Properties map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		title, _ := row.Properties["title"].(string)
		out[row.ID] = title
	}
	return out
}

// subscribeDelta PUTs one delta subscription as user, requires 204 and
// waits for its baseline.
func (e *liveEnv) subscribeDelta(t *testing.T, user, conn, key, path string) {
	t.Helper()
	body := fmt.Sprintf(`{"subscriptions":[{"key":%q,"path":%q,"mode":"delta"}]}`, key, path)
	if code, resp := e.putRaw(t, as(user), "/api/v1/_events/"+conn+"/subscriptions", body); code != http.StatusNoContent {
		t.Fatalf("PUT = %d %s, want 204", code, resp)
	}
	e.waitBaselines(t)
}

// nextDelta reads frames until a live:delta frame and decodes it. Other
// live frames fail the test.
func nextDelta(t *testing.T, c *sseClient) deltaFrame {
	t.Helper()
	for {
		f := c.next(t)
		switch f.event {
		case "entity:changed", "refresh", "ping":
		case "live:delta":
			var d deltaFrame
			if err := json.Unmarshal([]byte(f.data), &d); err != nil {
				t.Fatal(err)
			}
			return d
		default:
			t.Fatalf("frame = %+v, want live:delta", f)
		}
	}
}

// deltaQuiet asserts that no live frame arrives within quietWindow.
func deltaQuiet(t *testing.T, c *sseClient) {
	t.Helper()
	deadline := time.After(quietWindow)
	for {
		select {
		case f, ok := <-c.frames:
			if !ok {
				return
			}
			if strings.HasPrefix(f.event, "live:") {
				t.Fatalf("unexpected frame %+v", f)
			}
		case <-deadline:
			return
		}
	}
}

func ticket(id, title string) *entity.Entity {
	return &entity.Entity{ID: id, Type: "ticket", Properties: map[string]any{"title": title}}
}

func TestLiveDelta_PutValidation(t *testing.T) {
	env := newLiveEnv(t, nil)
	_, conn := env.open(t, "alice")
	cases := []struct {
		name, path, mode string
		want             int
	}{
		{"list delta", "/api/v1/tickets", "delta", http.StatusNoContent},
		{"list notify", "/api/v1/tickets", "notify", http.StatusNoContent},
		{"entity delta", "/api/v1/tickets/TKT-1", "delta", http.StatusBadRequest},
		{"view delta", "/api/v1/_views/ticket/TKT-1", "delta", http.StatusBadRequest},
		{"unknown mode", "/api/v1/tickets", "stream", http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"subscriptions":[{"key":"k","path":%q,"mode":%q}]}`, tc.path, tc.mode)
			code, resp := env.putRaw(t, as("alice"), "/api/v1/_events/"+conn+"/subscriptions", body)
			if code != tc.want {
				t.Fatalf("PUT = %d %s, want %d", code, resp, tc.want)
			}
			if tc.want == http.StatusBadRequest && !strings.Contains(resp, "invalid_mode") {
				t.Fatalf("body = %s, want invalid_mode", resp)
			}
		})
	}
}

func TestLiveDelta_ResetThenChanges(t *testing.T) {
	env := newLiveEnv(t, func(app *App) {
		seedEntity(app, ticket("TKT-1", "one"))
		seedEntity(app, ticket("TKT-2", "two"))
	})
	c, conn := env.open(t, "alice")
	env.subscribeDelta(t, "alice", conn, "board", "/api/v1/tickets?sort=id")

	first := nextDelta(t, c)
	if !first.Reset || first.Status != http.StatusOK || len(first.Rows) != 2 || first.Head == nil {
		t.Fatalf("first frame = %+v, want a reset with two rows and a head", first)
	}
	if !slices.Equal(first.Order, []string{"/api/v1/tickets/TKT-1", "/api/v1/tickets/TKT-2"}) {
		t.Fatalf("order = %v", first.Order)
	}
	deltaQuiet(t, c)

	update(t, env.app, ticket("TKT-1", "renamed"))
	d := nextDelta(t, c)
	if d.Reset || d.Remove != nil || d.Order != nil {
		t.Fatalf("frame = %+v, want one changed row only", d)
	}
	if got := d.titles(t); len(got) != 1 || got["TKT-1"] != "renamed" {
		t.Fatalf("rows = %v, want TKT-1 renamed", got)
	}

	write(t, env.app, ticket("TKT-3", "three"))
	d = nextDelta(t, c)
	if got := d.titles(t); len(got) != 1 || got["TKT-3"] != "three" || len(d.Order) != 3 || d.Head == nil {
		t.Fatalf("frame = %+v, want TKT-3 added with order and head", d)
	}

	if _, err := env.app.store.DeleteFace(context.Background(), entity.Ref{ID: "TKT-2", Face: entity.ImplicitFace}); err != nil {
		t.Fatal(err)
	}
	d = nextDelta(t, c)
	if d.Rows != nil || !slices.Equal(d.Remove, []string{"/api/v1/tickets/TKT-2"}) {
		t.Fatalf("frame = %+v, want TKT-2 removed", d)
	}
}

// aclProjectRows lets alice read the tickets and features that belong to
// PRJ-42, and only their titles; PRJ-9's rows are hidden.
func aclProjectRows(t *testing.T) func(app *App) {
	t.Helper()
	return aclProjectRowsGrant(t, map[string][]acl.FieldGrant{"ticket": {{Field: "title"}}})
}

// aclProjectRowsGrant is aclProjectRows with visible as the role's field
// grants; nil shows every field.
func aclProjectRowsGrant(t *testing.T, visible map[string][]acl.FieldGrant) func(app *App) {
	t.Helper()
	return func(app *App) {
		seedEntity(app, &entity.Entity{ID: "alice", Type: "person", Properties: map[string]any{"title": "Alice"}})
		seedEntity(app, &entity.Entity{ID: "PRJ-42", Type: "project", Properties: map[string]any{"title": "Granted"}})
		seedEntity(app, &entity.Entity{ID: "PRJ-9", Type: "project", Properties: map[string]any{"title": "Hidden"}})
		seedRelation(app, entity.NewRelation("alice", "editor-of", "PRJ-42"))
		seedEntity(app, ticket("TKT-VIS", "visible"))
		seedEntity(app, ticket("TKT-HID", "hidden"))
		seedRelation(app, entity.NewRelation("TKT-VIS", "belongs-to", "PRJ-42"))
		seedRelation(app, entity.NewRelation("TKT-HID", "belongs-to", "PRJ-9"))
		d := mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{"editor": {
				Read:    []string{"ticket", "feature"},
				Visible: visible,
			}},
			RoleRelations:       map[string]acl.RoleRelationDef{"editor-of": {Confers: "editor"}},
			InheritRolesThrough: []string{"belongs-to"},
		}, app.store)
		setTestACL(t, app, d)
		res, err := ResolverFromProfile("", app.Meta(), app.store, d, nil)
		if err != nil {
			t.Fatal(err)
		}
		setTestResolver(t, app, res)
	}
}

// A hidden row that changes or appears is never named; a hidden field that
// changes sends nothing; a row that becomes hidden is removed by the key the
// stream sent before.
func TestLiveDelta_ACL(t *testing.T) {
	env := newLiveEnv(t, aclProjectRows(t))
	c, conn := env.open(t, "alice")
	env.subscribeDelta(t, "alice", conn, "board", "/api/v1/tickets")

	first := nextDelta(t, c)
	if got := first.titles(t); len(got) != 1 || got["TKT-VIS"] != "visible" {
		t.Fatalf("reset rows = %v, want TKT-VIS only", got)
	}
	if code, body := env.get(t, "alice", "/api/v1/tickets/TKT-VIS"); code != http.StatusOK ||
		strings.Contains(string(body), "secret") {

		t.Fatalf("GET = %d %s", code, body)
	}
	if strings.Contains(string(first.Head), "TKT-HID") {
		t.Fatalf("head names a hidden row: %s", first.Head)
	}

	update(t, env.app, ticket("TKT-HID", "secret rename"))
	write(t, env.app, ticket("TKT-NEW", "secret new"))
	seedRelation(env.app, entity.NewRelation("TKT-NEW", "belongs-to", "PRJ-9"))
	vis := ticket("TKT-VIS", "visible")
	vis.Properties["status"] = "secret"
	update(t, env.app, vis)
	deltaQuiet(t, c)

	k := entity.RelationKey{From: "TKT-VIS", Type: "belongs-to", To: "PRJ-42"}
	if err := env.app.store.DeleteRelation(context.Background(), k); err != nil {
		t.Fatal(err)
	}
	d := nextDelta(t, c)
	if d.Rows != nil || !slices.Equal(d.Remove, []string{"/api/v1/tickets/TKT-VIS"}) {
		t.Fatalf("frame = %+v, want TKT-VIS removed", d)
	}
}

// A body the hub cannot diff sends live:changed, and the next replay it can
// diff sends a reset even when its hash equals the last one.
func TestLiveDelta_UndiffableFallsBackThenResets(t *testing.T) {
	c := &liveConn{subs: map[string]*liveSub{}, changed: map[string]struct{}{}, notify: make(chan struct{}, 1)}
	s := &liveSub{delta: true, needReset: true}
	c.subs["k"] = s

	commitDeltaLocked(c, "k", s, replayResult{ok: true, hash: "h1"})
	s.hash = "h1"
	frames := c.takeChanged()
	if len(frames) != 1 || frames[0].rows != nil {
		t.Fatalf("frames = %+v, want one live:changed", frames)
	}
	if ev, _ := encodeLiveFrame(frames[0]); ev != "live:changed" {
		t.Fatalf("event = %q", ev)
	}

	commitDeltaLocked(c, "k", s, replayResult{ok: true, hash: "h1"})
	if len(c.takeChanged()) != 0 {
		t.Fatal("an unchanged undiffable replay framed again")
	}

	rows := parseLiveRows(http.StatusOK, []byte(`{"data":[{"id":"A"}],"meta":{}}`))
	commitDeltaLocked(c, "k", s, replayResult{ok: true, hash: "h1", rows: rows})
	frames = c.takeChanged()
	if len(frames) != 1 || frames[0].rows == nil || !frames[0].reset {
		t.Fatalf("frames = %+v, want a reset", frames)
	}
}

func TestParseLiveRows(t *testing.T) {
	cases := []struct {
		name, body string
		status     int
		keys       []string
	}{
		{"self keys", `{"data":[{"id":"A","_self":"/x/A@en"},{"id":"A","_self":"/x/A@nl"}],"meta":{}}`,
			200, []string{"/x/A@en", "/x/A@nl"}},
		{"id fallback", `{"data":[{"id":"A"}]}`, 200, []string{"A"}},
		{"empty page", `{"data":[],"meta":{"total":0}}`, 200, []string{}},
		{"duplicate key", `{"data":[{"id":"A"},{"id":"A"}]}`, 200, nil},
		{"missing key", `{"data":[{"title":"x"}]}`, 200, nil},
		{"not a list", `{"error":"x"}`, 200, nil},
		{"mixed keys", `{"data":[{"id":"A","_self":"/x/A"},{"id":"B"}]}`, 200, nil},
		{"not json", `nope`, 200, nil},
		{"non-200", `{"errors":[]}`, 404, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lr := parseLiveRows(tc.status, []byte(tc.body))
			if tc.keys == nil {
				if lr != nil {
					t.Fatalf("rows = %+v, want nil", lr)
				}
				return
			}
			if lr == nil || lr.status != tc.status || len(lr.keys) != len(tc.keys) ||
				(len(tc.keys) > 0 && !slices.Equal(lr.keys, tc.keys)) {

				t.Fatalf("rows = %+v, want keys %v", lr, tc.keys)
			}
		})
	}
}

func TestDiffLiveRows(t *testing.T) {
	parse := func(body string) *liveRows {
		t.Helper()
		lr := parseLiveRows(http.StatusOK, []byte(body))
		if lr == nil {
			t.Fatalf("parse %s", body)
		}
		return lr
	}
	base := parse(`{"data":[{"id":"A","v":1},{"id":"B","v":1}],"meta":{"total":2}}`)
	_, sent := diffLiveRows("k", nil, base, false)

	t.Run("unchanged is no frame", func(t *testing.T) {
		if f, _ := diffLiveRows("k", sent, parse(`{"data":[{"id":"A","v":1},{"id":"B","v":1}],"meta":{"total":2}}`), false); f != nil {
			t.Fatalf("frame = %+v", f)
		}
	})
	t.Run("order only", func(t *testing.T) {
		f, _ := diffLiveRows("k", sent, parse(`{"data":[{"id":"B","v":1},{"id":"A","v":1}],"meta":{"total":2}}`), false)
		if f == nil || f.Rows != nil || f.Remove != nil || !slices.Equal(f.Order, []string{"B", "A"}) || f.Head != nil {
			t.Fatalf("frame = %+v", f)
		}
	})
	t.Run("head only", func(t *testing.T) {
		f, _ := diffLiveRows("k", sent, parse(`{"data":[{"id":"A","v":1},{"id":"B","v":1}],"meta":{"total":3}}`), false)
		if f == nil || f.Rows != nil || f.Order != nil || f.Head == nil {
			t.Fatalf("frame = %+v", f)
		}
	})
	t.Run("status change resets", func(t *testing.T) {
		f, next := diffLiveRows("k", sent, parseLiveRows(http.StatusNotFound, nil), false)
		if f == nil || !f.Reset || f.Status != http.StatusNotFound || f.Rows != nil || f.Head != nil {
			t.Fatalf("frame = %+v", f)
		}
		f, _ = diffLiveRows("k", next, base, false)
		if f == nil || !f.Reset || len(f.Rows) != 2 {
			t.Fatalf("frame after 404 = %+v, want a full reset", f)
		}
	})
	t.Run("coalesced rounds", func(t *testing.T) {
		f, _ := diffLiveRows("k", sent, parse(`{"data":[{"id":"B","v":2},{"id":"C","v":1}],"meta":{"total":2}}`), false)
		if f == nil || len(f.Rows) != 2 || !slices.Equal(f.Remove, []string{"A"}) || !slices.Equal(f.Order, []string{"B", "C"}) {
			t.Fatalf("frame = %+v", f)
		}
	})
}

func TestBodyCaptureCap(t *testing.T) {
	var b bodyCapture
	chunk := make([]byte, liveDeltaMaxBody/2+1)
	_, _ = b.Write(chunk)
	_, _ = b.Write(chunk)
	if b.rows(http.StatusOK) != nil {
		t.Fatal("a body over the cap parsed")
	}
	if lr := b.rows(http.StatusForbidden); lr == nil || lr.status != http.StatusForbidden {
		t.Fatal("a non-200 over the cap must still reset with its status")
	}
}

// A fallback stays quiet for a delta subscription and leaves it pending.
func TestLiveDelta_FallbackQuiet(t *testing.T) {
	h := newLiveHub(nil)
	c := h.register(principal.Principal{User: "alice", Tool: principal.ToolDataEntry})
	s := &liveSub{delta: true, url: "/api/v1/tickets"}
	c.subs["k"] = s
	h.fallback([]*replayPair{{subs: []subRef{{conn: c, key: "k", sub: s}}}}, fullRound)
	if len(c.takeChanged()) != 0 {
		t.Fatal("fallback framed a delta subscription")
	}
	if !h.hasPending() {
		t.Fatal("fallback did not leave the delta subscription pending")
	}
}

func newDeltaConn() (*liveConn, *liveSub) {
	c := &liveConn{subs: map[string]*liveSub{}, changed: map[string]struct{}{}, notify: make(chan struct{}, 1)}
	s := &liveSub{delta: true, needReset: true}
	c.subs["k"] = s
	return c, s
}

func rowsOf(t *testing.T, body string) *liveRows {
	t.Helper()
	lr := parseLiveRows(http.StatusOK, []byte(body))
	if lr == nil {
		t.Fatalf("parse %s", body)
	}
	return lr
}

// drain encodes every frame of one drain, as the stream goroutine does.
func drain(c *liveConn) []string {
	var events []string
	for _, f := range c.takeChanged() {
		if ev, _ := encodeLiveFrame(f); ev != "" {
			events = append(events, ev)
		}
	}
	return events
}

func TestLiveDelta_CommitAndDrain(t *testing.T) {
	a := `{"data":[{"id":"A","v":1}]}`
	b := `{"data":[{"id":"A","v":2}]}`

	t.Run("A to B to A before a drain sends nothing", func(t *testing.T) {
		c, s := newDeltaConn()
		commitDeltaLocked(c, "k", s, replayResult{ok: true, hash: "a", rows: rowsOf(t, a)})
		s.hash = "a"
		if got := drain(c); !slices.Equal(got, []string{"live:delta"}) {
			t.Fatalf("first drain = %v", got)
		}
		commitDeltaLocked(c, "k", s, replayResult{ok: true, hash: "b", rows: rowsOf(t, b)})
		s.hash = "b"
		commitDeltaLocked(c, "k", s, replayResult{ok: true, hash: "a", rows: rowsOf(t, a)})
		s.hash = "a"
		if got := drain(c); got != nil {
			t.Fatalf("drain after A-B-A = %v, want nothing", got)
		}
	})
	t.Run("undiffable with same hash while a reset is owed stays quiet", func(t *testing.T) {
		c, s := newDeltaConn()
		s.hash = "h"
		commitDeltaLocked(c, "k", s, replayResult{ok: true, hash: "h"})
		if len(c.changed) != 0 {
			t.Fatal("marked a frame")
		}
	})
	t.Run("a key marked with no rows owed refetches and owes a reset", func(t *testing.T) {
		c, s := newDeltaConn()
		s.needReset = false
		c.markChanged("k")
		if got := drain(c); !slices.Equal(got, []string{"live:changed"}) || !s.needReset {
			t.Fatalf("drain = %v, needReset = %v", got, s.needReset)
		}
	})
}

// A PUT that keeps a delta subscription keeps its rows; a mode change makes
// a new subscription that starts with a reset.
func TestLiveDelta_ReplaceKeepsOrResets(t *testing.T) {
	h := newLiveHub(nil)
	c := h.register(principal.Principal{User: "alice", Tool: principal.ToolDataEntry})
	target := liveTarget{url: "/api/v1/tickets", delta: true}
	added, refused := h.replace(c, map[string]liveTarget{"k": target})
	if refused != "" || len(added) != 1 || !added[0].sub.needReset {
		t.Fatalf("added = %+v", added)
	}
	first := added[0].sub
	first.needReset = false
	if added, _ = h.replace(c, map[string]liveTarget{"k": target}); len(added) != 0 || first.needReset || h.hasPending() {
		t.Fatal("a kept delta subscription was reset")
	}
	target.delta = false
	added, _ = h.replace(c, map[string]liveTarget{"k": target})
	if len(added) != 1 || added[0].sub == first || added[0].sub.delta {
		t.Fatalf("mode change kept the old subscription: %+v", added)
	}
}

// The stream drain diffs outside c.mu while rounds commit under it.
func TestLiveDelta_DrainRace(_ *testing.T) {
	c, s := newDeltaConn()
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 200 {
			body := fmt.Sprintf(`{"data":[{"id":"A","v":%d}]}`, i)
			lr := parseLiveRows(http.StatusOK, []byte(body))
			c.mu.Lock()
			commitDeltaLocked(c, "k", s, replayResult{ok: true, hash: strconv.Itoa(i), rows: lr})
			s.hash = strconv.Itoa(i)
			c.mu.Unlock()
		}
	})
	wg.Go(func() {
		for range 200 {
			drain(c)
		}
	})
	wg.Wait()
}
