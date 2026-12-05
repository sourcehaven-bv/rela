package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/comments"
	"github.com/Sourcehaven-BV/rela/internal/comments/memcomments"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/piles"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/records"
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

// A comment write wakes the comments subscription of a reader of the
// entity, and not of a principal who cannot read it.
func TestLiveRoutes_CommentWriteFramesReadersOnly(t *testing.T) {
	var svc *comments.Service
	env := newLiveEnv(t, func(app *App) {
		app.State().Meta.Comments = &metamodel.CommentsConfig{Enabled: true, On: []string{"ticket"}}
		var err error
		if svc, err = comments.NewService(memcomments.New(), nil); err != nil {
			t.Fatal(err)
		}
		app.SetComments(svc)
		seedEntity(app, ticket("TKT-1", "one"))
		// Both may read comments; only alice may read the ticket.
		setTestACL(t, app, mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{
				"viewer": {Read: []string{"ticket"}, Permissions: []string{acl.PermCommentRead}},
				"other":  {Permissions: []string{acl.PermCommentRead}},
			},
			Assignments: map[string]string{"alice": "viewer", "bob": "other"},
		}, app.store))
	})
	path := "/api/v1/_comments/ticket/TKT-1"
	if code, _ := env.get(t, "bob", path); code == http.StatusOK {
		t.Fatalf("bob reads the comments of a ticket he cannot read")
	}
	if code, b := env.get(t, "alice", path); code != http.StatusOK {
		t.Fatalf("alice reads the comments = %d %s, want 200", code, b)
	}
	alice, aconn := env.open(t, "alice")
	bob, bconn := env.open(t, "bob")
	env.subscribe(t, "alice", aconn, liveSubEntry{"c", path})
	env.subscribe(t, "bob", bconn, liveSubEntry{"c", path})

	ctx := principal.With(context.Background(), principal.Principal{User: "carol", Tool: principal.ToolDataEntry})
	if _, err := svc.Add(ctx, comments.Target{Type: "ticket", ID: "TKT-1"},
		comments.AddRequest{Anchor: comments.Anchor{Kind: comments.AnchorProperty, Ref: "title"}, Body: "hello"}); err != nil {
		t.Fatal(err)
	}
	requireChanged(t, alice, "c")
	liveQuiet(t, bob)

	// A refused write wakes nobody, and a comment on another entity does
	// not move this thread.
	unknown := principal.With(context.Background(), principal.Principal{})
	if _, err := svc.Add(unknown, comments.Target{Type: "ticket", ID: "TKT-1"},
		comments.AddRequest{Anchor: comments.Anchor{Kind: comments.AnchorProperty, Ref: "title"}, Body: "x"}); err == nil {
		t.Fatal("an unstamped author was accepted")
	}
	if _, err := svc.Add(ctx, comments.Target{Type: "ticket", ID: "TKT-2"},
		comments.AddRequest{Anchor: comments.Anchor{Kind: comments.AnchorProperty, Ref: "title"}, Body: "other"}); err != nil {
		t.Fatal(err)
	}
	liveQuiet(t, alice)
	if got := env.app.live.wakes.take(); len(got) != 0 {
		t.Fatalf("pending wakes = %v", got)
	}
}

// A pile write wakes its owner's pile list, and not another user's.
func TestLiveRoutes_PileWriteFramesItsOwnerOnly(t *testing.T) {
	svc := newPilesService(t)
	env := newLiveEnv(t, func(app *App) {
		if err := app.SetPiles(svc, stubScriptPiles{}); err != nil {
			t.Fatal(err)
		}
	})
	alice, aconn := env.open(t, "alice")
	bob, bconn := env.open(t, "bob")
	env.subscribe(t, "alice", aconn, liveSubEntry{"p", "/api/v1/_piles"})
	env.subscribe(t, "bob", bconn, liveSubEntry{"p", "/api/v1/_piles"})

	ctx := principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolDataEntry})
	if _, err := svc.Create(ctx, piles.CreateRequest{Name: "Mine"}); err != nil {
		t.Fatal(err)
	}
	requireChanged(t, alice, "p")
	liveQuiet(t, bob)
}

// A write to a record type wakes the subscriptions of that type only.
func TestLiveRoutes_RecordWriteWakesItsTypeOnly(t *testing.T) {
	f := &roundFilter{wakes: map[string]bool{records.Topic("hours"): true}}
	hours := &liveSub{wakeTopic: records.Topic("hours")}
	ledger := &liveSub{wakeTopic: records.Topic("ledger")}
	if !f.selects(hours) || f.selects(ledger) {
		t.Fatalf("hours selected %v, ledger selected %v", f.selects(hours), f.selects(ledger))
	}
	pile := &liveSub{learnedWake: piles.Topic("alice")}
	if f.selects(pile) || !(&roundFilter{wakes: map[string]bool{piles.AnyTopic: true}}).selects(pile) {
		t.Fatal("a pile subscription follows its owner's topic and the any-owner topic")
	}
	lp, err := parseLivePath("/api/v1/_records/hours/_aggregate?bucket=day", newTestAppV1(t).State().Meta)
	if err != nil || lp.wakeTopic != records.Topic("hours") || !lp.heavy {
		t.Fatalf("aggregate without owner = %+v %v, want the type's topic and heavy", lp, err)
	}
}

// A route subscription with a wake topic takes part in the safety turns, so
// a write on another node reaches it within the safety period.
func TestLiveRoutes_WokenRoutesTakeSafetyTurns(t *testing.T) {
	h := newLiveHub(func() *metamodel.Metamodel { return nil })
	h.safetySliceOf = func(string) uint64 { return 0 }
	now := inboxTick{slices: 1}
	for _, s := range []*liveSub{{wakeTopic: records.Topic("hours")}, {learnedWake: piles.Topic("alice")}} {
		if !h.safetyDue(now, "fp", s) {
			t.Errorf("%+v not due on a safety turn", s)
		}
	}
	if h.safetyDue(now, "fp", &liveSub{url: "/api/v1/tickets"}) {
		t.Error("a list subscription without a wake took a safety turn")
	}
	if h.safetyDue(now, "fp", &liveSub{wakeTopic: records.Topic("hours"), gantt: true}) {
		t.Error("a heavy woken route took a safety turn")
	}
}

// A command job frames its owner's subscription as output arrives; another
// principal's subscription to the same job gets the uniform 404 and no
// frame.
func TestLiveRoutes_JobProgressFramesItsOwnerOnly(t *testing.T) {
	env := newLiveEnv(t, func(app *App) {
		bindRepo(app, t.TempDir())
		app.commands.authz = ungatedAuthorizer{}
		app.Cfg().Commands = map[string]CommandConfig{
			"slow": {Label: "Slow", Context: "global", Script: "sleep 0.3; echo one; sleep 0.3; echo two"},
		}
	})
	code, body := env.post(t, "alice", "/api/v1/_jobs?command=slow")
	if code != http.StatusCreated {
		t.Fatalf("start = %d %s", code, body)
	}
	var job JobView
	if err := json.Unmarshal([]byte(body), &job); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/_jobs/" + job.ID
	if code, _ := env.get(t, "bob", path); code != http.StatusNotFound {
		t.Fatalf("bob reads alice's job: %d", code)
	}
	alice, aconn := env.open(t, "alice")
	bob, bconn := env.open(t, "bob")
	env.subscribe(t, "alice", aconn, liveSubEntry{"j", path})
	env.subscribe(t, "bob", bconn, liveSubEntry{"j", path})

	requireChanged(t, alice, "j")
	deadline := time.Now().Add(5 * time.Second)
	for {
		code, b := env.get(t, "alice", path)
		if err := json.Unmarshal(b, &job); code != http.StatusOK || err != nil {
			t.Fatalf("job read = %d %v", code, err)
		}
		if job.Done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the job did not end")
		}
		changedKeys(t, alice, 1)
	}
	if !job.Success || strings.Join(job.Lines, ",") != "one,two" {
		t.Fatalf("job = %+v, want success with lines one,two", job)
	}
	liveQuiet(t, bob)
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

// Cancel interrupts a running job, which ends done and not successful; the
// running cap per caller answers 429.
func TestLiveRoutes_JobCancelAndRunningCap(t *testing.T) {
	env := newLiveEnv(t, func(app *App) {
		bindRepo(app, t.TempDir())
		app.commands.authz = ungatedAuthorizer{}
		app.Cfg().Commands = map[string]CommandConfig{
			"long": {Label: "Long", Context: "global", Script: "sleep 30"},
		}
	})
	var ids []string
	for range jobMaxRunningPerOwner {
		code, body := env.post(t, "alice", "/api/v1/_jobs?command=long")
		if code != http.StatusCreated {
			t.Fatalf("start = %d %s", code, body)
		}
		var job JobView
		if err := json.Unmarshal([]byte(body), &job); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, job.ID)
	}
	if code, body := env.post(t, "alice", "/api/v1/_jobs?command=long"); code != http.StatusTooManyRequests {
		t.Fatalf("start past the running cap = %d %s, want 429", code, body)
	}
	for _, id := range ids {
		if code, body := env.post(t, "alice", "/api/v1/_jobs/"+id+"/_cancel"); code != http.StatusNoContent {
			t.Fatalf("cancel = %d %s", code, body)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for _, id := range ids {
		for {
			var job JobView
			code, b := env.get(t, "alice", "/api/v1/_jobs/"+id)
			if err := json.Unmarshal(b, &job); code != http.StatusOK || err != nil {
				t.Fatalf("read = %d %v", code, err)
			}
			if job.Done {
				if job.Success {
					t.Fatalf("cancelled job = %+v, want not successful", job)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("a cancelled job did not end")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}
