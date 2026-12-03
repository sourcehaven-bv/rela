package httpapi

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// newLiveGanttEnv is a gantt app where alice reads the types in reads.
// PRJ-A contains PRJ-B and has EPIC-H.
func newLiveGanttEnv(t *testing.T, reads ...string) *liveEnv {
	t.Helper()
	return newLiveEnvFor(t, newGanttTestApp(t), func(app *App) {
		seedProject(app, "PRJ-A", "Root", map[string]any{"status": "open"})
		seedProject(app, "PRJ-B", "Child", map[string]any{
			"planned_start": "2026-01-10", "planned_end": "2026-03-01", "status": "open"})
		seedEpic(app, "EPIC-H", "Hidden", "2026-02-01", "2026-09-30")
		seedRelation(app, &entity.Relation{From: "PRJ-A", Type: "contains", To: "PRJ-B"})
		seedRelation(app, &entity.Relation{From: "PRJ-A", Type: "has-epic", To: "EPIC-H"})
		setTestACL(t, app, mustNewACL(t, &acl.Policy{
			Roles:       map[string]acl.RoleDef{"viewer": {Read: reads}},
			Assignments: map[string]string{"alice": "viewer"},
		}, app.store))
	})
}

// A hidden child's dates never move the folded tree the subscriber sees, so
// they send no frame; a visible child's dates do.
func TestLiveGantt_GatesBeforeFold(t *testing.T) {
	env := newLiveGanttEnv(t, "project")
	c, conn := env.open(t, "alice")
	env.subscribe(t, "alice", conn,
		liveSubEntry{Key: "plan", Path: "/api/v1/_gantts/plan"},
		liveSubEntry{Key: "open", Path: "/api/v1/_gantts/plan?filter[status]=open&q=child"},
	)

	update(t, env.app, &entity.Entity{ID: "EPIC-H", Type: "epic",
		Properties: map[string]any{"title": "Hidden", "start": "2025-01-01", "end": "2027-12-31"}})
	write(t, env.app, &entity.Entity{ID: "EPIC-N", Type: "epic",
		Properties: map[string]any{"title": "New", "start": "2025-01-01", "end": "2027-12-31"}})
	seedRelation(env.app, &entity.Relation{From: "PRJ-B", Type: "has-epic", To: "EPIC-N"})
	deltaQuiet(t, c)

	update(t, env.app, &entity.Entity{ID: "PRJ-B", Type: "project", Properties: map[string]any{
		"title": "Child", "planned_start": "2026-01-10", "planned_end": "2026-05-01", "status": "open"}})
	got := changedKeys(t, c, 2)
	if !slices.Contains(got, "plan") || !slices.Contains(got, "open") {
		t.Fatalf("frames = %v, want plan and open", got)
	}
}

// The control for TestLiveGantt_GatesBeforeFold: the same epic write moves
// the tree for a reader who can see epics.
func TestLiveGantt_EpicWriteFramesForAReader(t *testing.T) {
	env := newLiveGanttEnv(t, "project", "epic")
	c, conn := env.open(t, "alice")
	env.subscribe(t, "alice", conn, liveSubEntry{Key: "plan", Path: "/api/v1/_gantts/plan"})

	update(t, env.app, &entity.Entity{ID: "EPIC-H", Type: "epic",
		Properties: map[string]any{"title": "Hidden", "start": "2025-01-01", "end": "2027-12-31"}})
	if got := changedKeys(t, c, 1); got[0] != "plan" {
		t.Fatalf("frames = %v, want plan", got)
	}
}

// Anonymous callers share one identity; the gantt cap bounds them together.
func TestLiveGantt_AnonymousShareTheGanttCap(t *testing.T) {
	env := newLiveEnvFor(t, newGanttTestApp(t), nil)
	for i := range liveMaxGanttPerIdentity / liveMaxGanttPerConn {
		_, cn := env.open(t, "")
		env.subscribe(t, "", cn, liveSubEntry{Key: "a", Path: "/api/v1/_gantts/plan?q=a" + string(rune('0'+i))},
			liveSubEntry{Key: "b", Path: "/api/v1/_gantts/plan?q=b" + string(rune('0'+i))})
	}
	_, cn := env.open(t, "")
	code, body := env.put(t, as(""), cn, liveSubEntry{Key: "x", Path: "/api/v1/_gantts/plan"})
	if code != http.StatusTooManyRequests || !strings.Contains(body, "too_many_gantts") {
		t.Fatalf("anonymous gantt past the cap = %d %s, want 429 too_many_gantts", code, body)
	}
}

func TestLiveGantt_Caps(t *testing.T) {
	env := newLiveGanttEnv(t, "project")
	_, conn := env.open(t, "alice")
	gantt := func(key string) liveSubEntry {
		return liveSubEntry{Key: key, Path: "/api/v1/_gantts/plan?q=" + key}
	}

	code, body := env.put(t, as("alice"), conn, gantt("a"), gantt("b"), gantt("c"))
	if code != http.StatusBadRequest || !strings.Contains(body, "too_many_gantts") {
		t.Fatalf("three gantts on one stream = %d %s, want 400 too_many_gantts", code, body)
	}

	for i := range liveMaxGanttPerIdentity / liveMaxGanttPerConn {
		_, cn := env.open(t, "alice")
		env.subscribe(t, "alice", cn, gantt("a"+string(rune('0'+i))), gantt("b"+string(rune('0'+i))))
	}
	code, body = env.put(t, as("alice"), conn, gantt("x"))
	if code != http.StatusTooManyRequests || !strings.Contains(body, "too_many_gantts") {
		t.Fatalf("gantt past the identity cap = %d %s, want 429 too_many_gantts", code, body)
	}

	code, body = env.putRaw(t, as("alice"), "/api/v1/_events/"+conn+"/subscriptions",
		`{"subscriptions":[{"key":"d","path":"/api/v1/_gantts/plan","mode":"delta"}]}`)
	if code != http.StatusBadRequest || !strings.Contains(body, "invalid_mode") {
		t.Fatalf("delta gantt = %d %s, want 400 invalid_mode", code, body)
	}
}
