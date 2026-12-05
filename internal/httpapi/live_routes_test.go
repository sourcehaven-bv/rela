package httpapi

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// aliceReadsTicketsOnly gives alice the reader role over tickets; bob gets
// no role.
func aliceReadsTicketsOnly(t *testing.T, app *App) {
	t.Helper()
	setTestACL(t, app, mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"ticket"}}},
		Assignments: map[string]string{"alice": "viewer"},
	}, app.store))
}

// A search subscription is framed by a visible match and not by a hidden
// one: search runs in the subscriber's read scope.
func TestLiveRoutes_SearchGatesHiddenMatches(t *testing.T) {
	env := newLiveEnv(t, func(app *App) {
		seedEntity(app, ticket("TKT-1", "alpha one"))
		aliceReadsTicketsOnly(t, app)
	})
	c, conn := env.open(t, "alice")
	env.subscribe(t, "alice", conn, liveSubEntry{"s", "/api/v1/_search?q=alpha"})

	write(t, env.app, &entity.Entity{ID: "DOC-1", Type: "document", Properties: map[string]any{"title": "alpha doc"}})
	liveQuiet(t, c)

	write(t, env.app, ticket("TKT-2", "alpha two"))
	requireChanged(t, c, "s")
}

// Under a UI the replay reaches the UI routes httpapi builds, as Host.API
// does; a headless router does not serve them, live or not.
func TestLiveRoutes_ReplayServesUIRoutesUnderAUI(t *testing.T) {
	for name, ui := range map[string]bool{"with a UI": true, "headless": false} {
		t.Run(name, func(t *testing.T) {
			app := newTestAppV1(t)
			var opts []RouterOption
			if ui {
				opts = append(opts, WithUI(func(h UIHost) UI { return &recordingUI{host: h} }))
			}
			app.NewRouter(opts...)
			res := replayHash(context.Background(), *app.live.replay.Load(),
				principal.Principal{User: "alice", Tool: principal.ToolDataEntry}, "/api/v1/_nav_status", false)
			if got := res.status == http.StatusOK; got != ui {
				t.Fatalf("replay of /_nav_status = %d, want 200 only under a UI", res.status)
			}
		})
	}
}

// post POSTs an empty body to path as user.
func (e *liveEnv) post(t *testing.T, user, path string) (code int, body string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, e.srv.URL+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(testUserHeader, user)
	resp, err := e.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// Route shapes that read every row of a type (documents, sankeys,
// dashboards and their cards, a search that counts by group) share the
// diagram caps with gantts; a plain search does not.
func TestLiveRoutes_HeavyShapesShareTheDiagramCaps(t *testing.T) {
	meta := newTestAppV1(t).State().Meta
	for _, tc := range []struct {
		path  string
		heavy bool
	}{
		{"/api/v1/_documents/x", true},
		{"/api/v1/_sankeys/flow", true},
		{"/api/v1/_dashboard?name=home", true},
		{"/api/v1/_dashboard/card?name=home&card=c1", true},
		{"/api/v1/_search?q=type:ticket&group_by=status", true},
		{"/api/v1/_search?q=type:ticket", false},
		{"/api/v1/_nav_status", false},
	} {
		lp, err := parseLivePath(tc.path, meta)
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		if lp.heavy != tc.heavy {
			t.Errorf("%s heavy = %v, want %v", tc.path, lp.heavy, tc.heavy)
		}
	}
	req := liveSubscriptionRequest{Subscriptions: []liveSubscription{
		{Key: "a", Path: "/api/v1/_documents/x"},
		{Key: "b", Path: "/api/v1/_search?q=type:ticket&group_by=status"},
		{Key: "c", Path: "/api/v1/_dashboard?name=home"},
	}}
	if _, bad := liveTargets(req, meta); bad == nil || bad.code != "too_many_gantts" {
		t.Fatalf("three heavy subscriptions on one stream = %+v, want too_many_gantts", bad)
	}
}
