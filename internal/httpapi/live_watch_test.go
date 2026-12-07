package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// watchRound is what one Watch round saw: its keys and a GET of TKT-1
// through Host.API with the round's context.
type watchRound struct {
	keys []string
	code int
	body string
}

// watchUI runs Host.Watch from a MountAPI route (/api/v1/_watch) until the
// request ends, and reports rounds and the result on channels.
type watchUI struct {
	recordingUI
	subs   []uihost.LiveSub
	rounds chan watchRound
	done   chan error
}

func (u *watchUI) MountAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/_watch", func(_ http.ResponseWriter, r *http.Request) {
		u.done <- u.host.Watch(r.Context(), u.subs, func(ctx context.Context, keys []string) {
			code, body, err := loopGet(ctx, u.host, "/api/v1/tickets/TKT-1")
			if err != nil {
				body = []byte(err.Error())
			}
			u.rounds <- watchRound{keys: keys, code: code, body: string(body)}
		})
	})
}

func newWatchEnv(t *testing.T, subs []uihost.LiveSub, setup func(app *App)) (*liveEnv, *watchUI) {
	t.Helper()
	ui := &watchUI{subs: subs, rounds: make(chan watchRound, 16), done: make(chan error, 1)}
	env := newLiveEnvFor(t, newTestAppV1(t), setup,
		WithUI(func(h UIHost) UI { ui.host = h; return ui }))
	return env, ui
}

// startWatch calls /api/v1/_watch as user and returns the function that ends the
// request.
func (e *liveEnv) startWatch(t *testing.T, user string) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.srv.URL+"/api/v1/_watch", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(testUserHeader, user)
	go func() {
		if res, err := e.srv.Client().Do(req); err == nil {
			_ = res.Body.Close()
		}
	}()
	return cancel
}

// waitConns waits until the hub has n connections, all baselined.
func (e *liveEnv) waitConns(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		e.app.live.mu.Lock()
		got := len(e.app.live.conns)
		e.app.live.mu.Unlock()
		if got == n && e.app.live.allBaselined() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the hub did not reach %d baselined connections", n)
}

func nextRound(t *testing.T, ui *watchUI) watchRound {
	t.Helper()
	select {
	case r := <-ui.rounds:
		return r
	case err := <-ui.done:
		t.Fatalf("Watch returned %v before a round", err)
	case <-time.After(3 * time.Second):
		t.Fatal("no round")
	}
	return watchRound{}
}

func watchResult(t *testing.T, ui *watchUI) error {
	t.Helper()
	select {
	case err := <-ui.done:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("Watch did not return")
	}
	return nil
}

// AC7: a write calls round with the changed key, and each round resolves
// identity afresh: a membership removed between rounds narrows the next
// round's reads.
func TestWatch_RoundsResolveIdentityAfresh(t *testing.T) {
	env, ui := newWatchEnv(t, []uihost.LiveSub{{Key: "detail", Path: "/api/v1/tickets/TKT-1"}}, func(app *App) {
		seedEntity(app, ticket1("one"))
		seedEntity(app, &entity.Entity{ID: "alice", Type: "person", Properties: map[string]any{"title": "Alice"}})
		seedEntity(app, &entity.Entity{ID: "editors", Type: "person", Properties: map[string]any{"title": "Editors"}})
		seedRelation(app, entity.NewRelation("alice", "member-of", "editors"))
		setTestACL(t, app, mustNewACL(t, &acl.Policy{
			Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"ticket"}}},
			Assignments: map[string]string{"editors": "viewer"},
		}, app.store))
	})
	env.startWatch(t, "alice")
	r := nextRound(t, ui)
	if !slices.Equal(r.keys, []string{"detail"}) || r.code != http.StatusOK || !strings.Contains(r.body, "one") {
		t.Fatalf("initial round = %+v, want [detail] and a 200", r)
	}
	env.waitConns(t, 1)

	update(t, env.app, ticket1("two"))
	r = nextRound(t, ui)
	if !slices.Equal(r.keys, []string{"detail"}) || r.code != http.StatusOK || !strings.Contains(r.body, "two") {
		t.Fatalf("first round = %+v, want [detail] and a 200 with the new title", r)
	}

	k := entity.RelationKey{From: "alice", Type: "member-of", To: "editors"}
	if err := env.app.store.DeleteRelation(context.Background(), k); err != nil {
		t.Fatal(err)
	}
	r = nextRound(t, ui)
	if !slices.Equal(r.keys, []string{"detail"}) || r.code != http.StatusNotFound {
		t.Fatalf("round after losing access = %+v, want [detail] and a 404", r)
	}
}

// AC8: Watch returns when the request ends.
func TestWatch_EndsWithContext(t *testing.T) {
	env, ui := newWatchEnv(t, []uihost.LiveSub{{Key: "detail", Path: "/api/v1/tickets/TKT-1"}}, func(app *App) {
		seedEntity(app, ticket1("one"))
	})
	cancel := env.startWatch(t, "alice")
	env.waitConns(t, 1)
	cancel()
	if err := watchResult(t, ui); err != nil {
		t.Fatalf("Watch after the request ended = %v, want nil", err)
	}
	env.waitConns(t, 0)
}

// AC8: Watch returns on a config change.
func TestWatch_EndsOnConfigChange(t *testing.T) {
	env, ui := newWatchEnv(t, []uihost.LiveSub{{Key: "detail", Path: "/api/v1/tickets/TKT-1"}}, func(app *App) {
		seedEntity(app, ticket1("one"))
	})
	env.startWatch(t, "alice")
	env.waitConns(t, 1)
	env.app.broker.broadcast(sseConfigChanged)
	if err := watchResult(t, ui); !errors.Is(err, uihost.ErrWatchConfigChanged) {
		t.Fatalf("Watch after a config change = %v, want ErrWatchConfigChanged", err)
	}
}

// AC8: Watch returns when the credential expires.
func TestWatch_EndsAtCredentialExpiry(t *testing.T) {
	_, ui := newWatchEnv(t, nil, nil)
	ctx := withCredentialExpiry(watchContext("alice"), time.Now().Add(50*time.Millisecond))
	go func() {
		ui.done <- ui.host.Watch(ctx, nil, func(context.Context, []string) {})
	}()
	if err := watchResult(t, ui); !errors.Is(err, uihost.ErrWatchExpired) {
		t.Fatalf("Watch at expiry = %v, want ErrWatchExpired", err)
	}
}

// watchContext is a context as the /api/ edge leaves it for user.
func watchContext(user string) context.Context {
	p := principal.Principal{User: user, Tool: principal.ToolDataEntry}
	ctx := principal.With(context.Background(), p)
	ctx = context.WithValue(ctx, replayPrincipalKey{}, p)
	return withAPIEdge(ctx, time.Now(), false)
}

// AC6: Watch refuses what the subscription PUT refuses, and callers that
// did not pass the edge.
func TestWatch_Refusals(t *testing.T) {
	_, ui := newWatchEnv(t, nil, nil)
	tooMany := make([]uihost.LiveSub, liveMaxPerConn+1)
	for i := range tooMany {
		tooMany[i] = uihost.LiveSub{Key: fmt.Sprintf("k%d", i), Path: "/api/v1/tickets"}
	}
	expired := withCredentialExpiry(watchContext("alice"), time.Now().Add(-time.Second))
	noEdge := principal.With(context.Background(), principal.Principal{User: "alice"})
	stale := withAPIEdge(principal.With(context.Background(), principal.Principal{User: "alice"}),
		time.Now().Add(-2*time.Minute), false)
	stale = context.WithValue(stale, replayPrincipalKey{}, principal.Principal{User: "alice"})
	tests := []struct {
		name string
		ctx  func() context.Context
		subs []uihost.LiveSub
	}{
		{"no edge", fixed(noEdge), nil},
		{"stale edge", fixed(stale), nil},
		{"no principal", fixed(withAPIEdge(context.Background(), time.Now(), false)), nil},
		{"expired credential", fixed(expired), nil},
		{"bad path", fixed(watchContext("alice")), []uihost.LiveSub{{Key: "a", Path: "/api/v1/_events"}}},
		{"bad key", fixed(watchContext("alice")), []uihost.LiveSub{{Key: "a b", Path: "/api/v1/tickets"}}},
		{"duplicate key", fixed(watchContext("alice")), []uihost.LiveSub{
			{Key: "a", Path: "/api/v1/tickets"}, {Key: "a", Path: "/api/v1/features"},
		}},
		{"too many", fixed(watchContext("alice")), tooMany},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ui.host.Watch(tc.ctx(), tc.subs, func(context.Context, []string) {})
			if !errors.Is(err, uihost.ErrWatchRefused) {
				t.Errorf("Watch = %v, want ErrWatchRefused", err)
			}
		})
	}
	if err := ui.host.Watch(watchContext("alice"), nil, nil); err == nil {
		t.Error("Watch with a nil round = nil, want an error")
	}
}

// AC6: Watch refuses past the per-identity cap shared with _events streams.
func TestWatch_RefusesOverIdentityCap(t *testing.T) {
	env, ui := newWatchEnv(t, nil, nil)
	for i := range liveMaxPerIdentity / liveMaxPerConn {
		_, conn := env.open(t, "alice")
		subs := make([]liveSubEntry, liveMaxPerConn)
		for j := range subs {
			subs[j] = liveSubEntry{fmt.Sprintf("k%d", j), fmt.Sprintf("/api/v1/tickets?page=%d", i*liveMaxPerConn+j+1)}
		}
		env.subscribe(t, "alice", conn, subs...)
	}
	err := ui.host.Watch(watchContext("alice"), []uihost.LiveSub{{Key: "x", Path: "/api/v1/tickets"}},
		func(context.Context, []string) {})
	if !errors.Is(err, uihost.ErrWatchRefused) || !strings.Contains(err.Error(), "too_many_subscriptions") {
		t.Fatalf("Watch over the identity cap = %v, want too_many_subscriptions", err)
	}
}

// fixed returns a function that returns ctx, for test tables.
func fixed(ctx context.Context) func() context.Context {
	return func() context.Context { return ctx }
}

// Watch accepts the callers an _events stream accepts. In open mode an
// anonymous caller is live: a write calls round with the changed key.
func TestWatch_AnonymousInOpenModeIsLive(t *testing.T) {
	env, ui := newWatchEnv(t, []uihost.LiveSub{{Key: "detail", Path: "/api/v1/tickets/TKT-1"}}, func(app *App) {
		seedEntity(app, ticket1("one"))
	})
	env.startWatch(t, "")
	if r := nextRound(t, ui); r.code != http.StatusOK {
		t.Fatalf("initial anonymous round = %+v, want a 200", r)
	}
	env.waitConns(t, 1)
	update(t, env.app, ticket1("two"))
	if r := nextRound(t, ui); !slices.Equal(r.keys, []string{"detail"}) || !strings.Contains(r.body, "two") {
		t.Fatalf("anonymous round after a write = %+v, want [detail] with the new title", r)
	}
}

// A mode whose edge refuses anonymous callers refuses them before Watch
// runs, for _events and a watching UI route alike: JWT mode, and any mode
// with a declarative ACL, whose edge answers 401 for an unnamed stamp. This
// pins the edge Watch relies on; it held before Watch accepted anonymous
// callers too.
func TestWatch_AnonymousRefusedWhereEventsRefuses(t *testing.T) {
	jwt := func(t *testing.T, app *App) {
		t.Helper()
		seedEntity(app, ticket1("one"))
		if err := app.SetJWTGate(JWTGateConfig{
			Verifier:   gateVerifier{validToken: "good.jwt.token", subject: "alice"},
			HeaderName: "X-Auth-Assertion",
		}); err != nil {
			t.Fatal(err)
		}
	}
	headerACL := func(t *testing.T, app *App) {
		t.Helper()
		seedEntity(app, ticket1("one"))
		setTestACL(t, app, mustNewACL(t, &acl.Policy{
			Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"ticket"}}},
			Assignments: map[string]string{"alice": "viewer"},
		}, app.store))
	}
	for _, tc := range []struct {
		name  string
		setup func(*testing.T, *App)
	}{
		{"jwt", jwt},
		{"header with acl", headerACL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, ui := newWatchEnv(t, []uihost.LiveSub{{Key: "detail", Path: "/api/v1/tickets/TKT-1"}},
				func(app *App) { tc.setup(t, app) })
			for _, path := range []string{"/api/v1/_events", "/api/v1/_watch"} {
				if code := anonymousStatus(t, env, path); code != http.StatusUnauthorized {
					t.Errorf("anonymous %s = %d, want 401", path, code)
				}
			}
			select {
			case err := <-ui.done:
				t.Fatalf("Watch ran for a refused caller: %v", err)
			default:
			}
		})
	}
}

// anonymousStatus is the status of an anonymous GET of path. A stream the
// edge let through would block, so the request times out and the test
// fails rather than hanging.
func anonymousStatus(t *testing.T, env *liveEnv, path string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.srv.URL+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	res, err := env.srv.Client().Do(req)
	if err != nil {
		t.Fatalf("anonymous %s: %v", path, err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

// Anonymous callers share one identity, as on _events: the total cap does
// not apply to them, so a watch past liveMaxPerIdentity is accepted.
func TestWatch_AnonymousSkipsIdentityCap(t *testing.T) {
	env, ui := newWatchEnv(t, nil, nil)
	for i := range liveMaxPerIdentity / liveMaxPerConn {
		_, conn := env.open(t, "")
		subs := make([]liveSubEntry, liveMaxPerConn)
		for j := range subs {
			subs[j] = liveSubEntry{fmt.Sprintf("k%d", j), fmt.Sprintf("/api/v1/tickets?page=%d", i*liveMaxPerConn+j+1)}
		}
		env.subscribe(t, "", conn, subs...)
	}
	ctx, cancel := context.WithCancel(watchContext(principal.Unknown))
	started := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- ui.host.Watch(ctx, []uihost.LiveSub{{Key: "x", Path: "/api/v1/tickets"}},
			func(context.Context, []string) { started <- struct{}{} })
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("anonymous Watch past the identity cap = %v, want it accepted", err)
	case <-time.After(3 * time.Second):
		t.Fatal("no first round")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Watch after ctx end = %v, want nil", err)
	}
}

// The loopback reads of every watch round together hold at most
// liveWatchParallel slots: with every slot taken, a round's read waits, and
// it runs once a slot frees. A watch that ends while its read waits returns.
func TestWatch_ConcurrentRoundReadsAreBounded(t *testing.T) {
	env, ui := newWatchEnv(t, []uihost.LiveSub{{Key: "detail", Path: "/api/v1/tickets/TKT-1"}}, func(app *App) {
		seedEntity(app, ticket1("one"))
	})
	slots := env.app.live.watchRounds
	for range liveWatchParallel {
		slots <- struct{}{}
	}
	t.Cleanup(func() {
		for len(slots) > 0 {
			<-slots
		}
	})
	stop := env.startWatch(t, "")
	select {
	case r := <-ui.rounds:
		t.Fatalf("a round read ran with every slot taken: %+v", r)
	case <-time.After(150 * time.Millisecond):
	}
	<-slots
	if r := nextRound(t, ui); r.code != http.StatusOK {
		t.Fatalf("round after a slot freed = %+v, want a 200", r)
	}

	for len(slots) < liveWatchParallel {
		slots <- struct{}{}
	}
	env.waitConns(t, 1)
	update(t, env.app, ticket1("two"))
	select {
	case r := <-ui.rounds:
		t.Fatalf("a round read ran with every slot taken: %+v", r)
	case <-time.After(150 * time.Millisecond):
	}
	stop()
	select {
	case r := <-ui.rounds:
		if r.code == http.StatusOK {
			t.Fatalf("round read of an ended watch = %+v, want it to fail", r)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the waiting read did not end with its watch")
	}
	if err := watchResult(t, ui); err != nil {
		t.Fatalf("Watch after its request ended = %v, want nil", err)
	}
}
