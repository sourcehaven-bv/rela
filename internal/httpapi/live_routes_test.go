package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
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
		{"/api/v1/_nav_status", true},
		{"/api/v1/_nav_items", false},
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

// Heavy route shapes count toward the per-identity diagram cap across
// streams, as gantts do.
func TestLiveRoutes_HeavyShapesCountAcrossStreams(t *testing.T) {
	env := newLiveEnv(t, nil)
	for i := range liveMaxGanttPerIdentity / liveMaxGanttPerConn {
		_, conn := env.open(t, "alice")
		env.subscribe(t, "alice", conn,
			liveSubEntry{"a", fmt.Sprintf("/api/v1/_documents/d%d", i)},
			liveSubEntry{"b", fmt.Sprintf("/api/v1/_sankeys/s%d", i)})
	}
	_, conn := env.open(t, "alice")
	code, body := env.put(t, http.Header{testUserHeader: {"alice"}}, conn, liveSubEntry{"c", "/api/v1/_dashboard?name=home"})
	if code != http.StatusTooManyRequests || !strings.Contains(body, "too_many_gantts") {
		t.Fatalf("heavy subscription past the identity cap = %d %s, want 429 too_many_gantts", code, body)
	}
}

// A document's refresh and its export are no live paths.
func TestLiveRoutes_DocumentRefreshAndExportRefused(t *testing.T) {
	meta := newTestAppV1(t).State().Meta
	for _, p := range []string{"/api/v1/_documents/x?refresh=true", "/api/v1/_documents/x/" + exportSegment} {
		if _, err := parseLivePath(p, meta); err == nil {
			t.Errorf("%s accepted", p)
		}
	}
	if _, err := parseLivePath("/api/v1/_documents/x/TKT-1?return_to=%2Fl", meta); err != nil {
		t.Errorf("return_to refused: %v", err)
	}
}

// A write to an entity the subscriber cannot read frames none of these read
// routes: each answers only from what the subscriber reads.
func TestLiveRoutes_HiddenWriteFramesNoRoute(t *testing.T) {
	env := newLiveEnv(t, func(app *App) {
		seedEntity(app, ticket("TKT-1", "alpha one"))
		aliceReadsTicketsOnly(t, app)
	})
	c, conn := env.open(t, "alice")
	env.subscribe(t, "alice", conn,
		liveSubEntry{"nav", "/api/v1/_nav_status"},
		liveSubEntry{"items", "/api/v1/_nav_items"},
		liveSubEntry{"me", "/api/v1/_me"},
		liveSubEntry{"flows", "/api/v1/_flows"},
		liveSubEntry{"search", "/api/v1/_search?q=type:document&group_by=title"},
	)
	write(t, env.app, &entity.Entity{ID: "DOC-1", Type: "document", Properties: map[string]any{"title": "hidden"}})
	liveQuiet(t, c)
}
