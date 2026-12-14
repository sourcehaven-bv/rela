package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// caldavMembershipApp is the dynamic-collection app where alice may write
// tasks and no role grants a task delete beyond deleteGrant. rule is her
// `relations:` grant on the membership relation. TSK-A is a member of PRJ-1,
// TSK-B of nothing, and a task belongs to at most one project.
func caldavMembershipApp(t *testing.T, rule acl.RelationGrant, deleteGrant ...string) (*App, *audit.Memory) {
	t.Helper()
	app := caldavDynamicAppWith(t,
		[]*entity.Entity{
			mkProject("PRJ-1", "Alpha"), mkProject("PRJ-2", "Beta"),
			mkTaskIn("TSK-A", "member"), mkTaskIn("TSK-B", "loose"),
		},
		[]*entity.Relation{entity.NewRelation("TSK-A", "belongs-to", "PRJ-1")})
	meta := app.State().Meta
	one := 1
	def := meta.Relations["belongs-to"]
	def.MaxOutgoing = &one
	meta.Relations["belongs-to"] = def

	rule.Relation = "belongs-to"
	d := mustNewACL(t, &acl.Policy{
		Roles: map[string]acl.RoleDef{"planner": {
			Read: []string{"task", "project"}, Create: []string{"task"}, Update: []string{"task"},
			Delete:    deleteGrant,
			Relations: map[string][]acl.RelationGrant{"task": {rule}},
		}},
		Assignments: map[string]string{hiddenCalDAVUser: "planner"},
	}, app.store)
	sink := audit.NewMemory()
	svc := appbuildtest.New(meta, appbuildtest.WithStore(app.store), appbuildtest.WithFS(app.fs, app.paths),
		appbuildtest.WithDeclarative(d), appbuildtest.WithAudit(sink))
	rebindApp(app, app.fs, app.paths, svc)
	setTestACL(t, app, d)
	resolver, err := affordances.New(meta, storeRelationLookup{st: app.store}, d)
	if err != nil {
		t.Fatalf("affordances.New: %v", err)
	}
	setTestResolver(t, app, &policyResolver{inner: resolver})
	app.SetPrincipalResolver(func(*http.Request) principal.Principal {
		return principal.Principal{User: hiddenCalDAVUser, Tool: principal.ToolDataEntry}
	})
	return app, sink
}

func projectTaskPath(project, href string) string {
	return "/api/v1/_caldav/principal/calendars/project_tasks--" + project + "/" + href + ".ics"
}

func requireMember(t *testing.T, app *App, taskID, project string, want bool) {
	t.Helper()
	_, err := app.store.GetRelation(context.Background(),
		entity.RelationKey{From: taskID, Type: "belongs-to", To: project})
	if got := err == nil; got != want {
		t.Errorf("%s in %s = %v, want %v (%v)", taskID, project, got, want, err)
	}
}

func requireDenied(t *testing.T, sink *audit.Memory, rule string) {
	t.Helper()
	var got []string
	for _, r := range sink.Records() {
		if r.Op == audit.OpDeniedWrite {
			got = append(got, r.Summary)
		}
	}
	if len(got) != 1 || !strings.Contains(got[0], rule) {
		t.Errorf("denied-write records = %v, want one naming %s", got, rule)
	}
}

// TestCalDAV_RelationRules pins TKT-ZNS7V8 on CalDAV: a membership is a
// relation, so `create: false` and `remove: false` hold for joining, creating
// in, moving between and leaving a collection.
func TestCalDAV_RelationRules(t *testing.T) {
	no := false
	const (
		notCreatable = "relation-affordance:not-creatable:belongs-to"
		notRemovable = "relation-affordance:not-removable:belongs-to"
	)
	t.Run("create in a collection", func(t *testing.T) {
		app, sink := caldavMembershipApp(t, acl.RelationGrant{Create: &no})
		before := countStoredTasks(t, app)
		rec := doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-1", "NEW"), caldavDynamicBody("NEW", "new"))
		if rec.Code != http.StatusForbidden {
			t.Errorf("PUT = %d, want 403: %s", rec.Code, rec.Body)
		}
		if after := countStoredTasks(t, app); after != before {
			t.Errorf("tasks %d -> %d, want none created", before, after)
		}
		requireDenied(t, sink, notCreatable)
	})
	t.Run("join a collection", func(t *testing.T) {
		app, sink := caldavMembershipApp(t, acl.RelationGrant{Create: &no})
		rec := doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-1", "task--TSK-B@rela"),
			caldavDynamicBody("task--TSK-B@rela", "loose"))
		if rec.Code >= http.StatusBadRequest {
			t.Errorf("PUT = %d, want the stored to-do served back: %s", rec.Code, rec.Body)
		}
		if etag := rec.Header().Get("ETag"); etag != "" {
			t.Errorf("ETag = %q on a refused write, want none", etag)
		}
		requireMember(t, app, "TSK-B", "PRJ-1", false)
		requireDenied(t, sink, notCreatable)
	})
	t.Run("move to another collection", func(t *testing.T) {
		app, sink := caldavMembershipApp(t, acl.RelationGrant{Remove: &no}, "task")
		doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-2", "task--TSK-A@rela"),
			caldavDynamicBody("task--TSK-A@rela", "member"))
		requireMember(t, app, "TSK-A", "PRJ-1", true)
		requireMember(t, app, "TSK-A", "PRJ-2", false)
		requireDenied(t, sink, notRemovable)
	})
	t.Run("leave a collection", func(t *testing.T) {
		app, sink := caldavMembershipApp(t, acl.RelationGrant{Remove: &no}, "task")
		rec := doCalDAV(t, app, http.MethodDelete, projectTaskPath("PRJ-1", "task--TSK-A@rela"), "")
		if rec.Code != http.StatusForbidden {
			t.Errorf("DELETE = %d, want 403: %s", rec.Code, rec.Body)
		}
		requireMember(t, app, "TSK-A", "PRJ-1", true)
		requireDenied(t, sink, notRemovable)
	})
	t.Run("edit a member", func(t *testing.T) {
		app, _ := caldavMembershipApp(t, acl.RelationGrant{Create: &no, Remove: &no})
		rec := doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-1", "task--TSK-A@rela"),
			caldavDynamicBody("task--TSK-A@rela", "renamed"))
		if rec.Code >= http.StatusBadRequest {
			t.Errorf("PUT = %d: %s", rec.Code, rec.Body)
		}
		requireTaskState(t, app, "TSK-A", "renamed", "todo")
		requireMember(t, app, "TSK-A", "PRJ-1", true)
	})
	t.Run("allowed create", func(t *testing.T) {
		app, _ := caldavMembershipApp(t, acl.RelationGrant{})
		before := countStoredTasks(t, app)
		rec := doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-1", "NEW"), caldavDynamicBody("NEW", "new"))
		if rec.Code >= http.StatusBadRequest {
			t.Errorf("PUT = %d: %s", rec.Code, rec.Body)
		}
		if after := countStoredTasks(t, app); after != before+1 {
			t.Errorf("tasks %d -> %d, want one created", before, after)
		}
	})
}
