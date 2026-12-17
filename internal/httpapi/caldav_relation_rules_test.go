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
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// caldavMembershipApp is the dynamic-collection app where alice may write
// tasks, and delete them when canDelete is set. rule is her `relations:` grant
// on the membership relation. TSK-A is a member of PRJ-1, TSK-B of nothing,
// and a task belongs to at most one project.
func caldavMembershipApp(
	t *testing.T, rule acl.RelationGrant, canDelete bool, opts ...appbuildtest.Option,
) (*App, *audit.Memory) {
	t.Helper()
	return caldavMembershipAppWith(t, rule, canDelete, func(*metamodel.Metamodel) {}, opts...)
}

// caldavMembershipAppWith is caldavMembershipApp with edit changing the schema.
func caldavMembershipAppWith(
	t *testing.T, rule acl.RelationGrant, canDelete bool, edit func(*metamodel.Metamodel), opts ...appbuildtest.Option,
) (*App, *audit.Memory) {
	t.Helper()
	var deleteGrant []string
	if canDelete {
		deleteGrant = []string{"task"}
	}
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
	edit(meta)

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
	svc := appbuildtest.New(meta, append(opts, appbuildtest.WithStore(app.store),
		appbuildtest.WithFS(app.fs, app.paths), appbuildtest.WithDeclarative(d), appbuildtest.WithAudit(sink))...)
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
		app, sink := caldavMembershipApp(t, acl.RelationGrant{Create: &no}, false)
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
		app, sink := caldavMembershipApp(t, acl.RelationGrant{Create: &no}, false)
		rec := doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-1", "task--TSK-B@rela"),
			caldavDynamicBody("task--TSK-B@rela", "loose"))
		if rec.Code != http.StatusForbidden {
			t.Errorf("PUT = %d, want 403, so a moving client keeps the to-do where it was: %s", rec.Code, rec.Body)
		}
		requireMember(t, app, "TSK-B", "PRJ-1", false)
		requireDenied(t, sink, notCreatable)
	})
	t.Run("move to another collection", func(t *testing.T) {
		app, sink := caldavMembershipApp(t, acl.RelationGrant{Remove: &no}, true)
		doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-2", "task--TSK-A@rela"),
			caldavDynamicBody("task--TSK-A@rela", "member"))
		requireMember(t, app, "TSK-A", "PRJ-1", true)
		requireMember(t, app, "TSK-A", "PRJ-2", false)
		requireDenied(t, sink, notRemovable)
	})
	t.Run("leave a collection", func(t *testing.T) {
		app, sink := caldavMembershipApp(t, acl.RelationGrant{Remove: &no}, true)
		rec := doCalDAV(t, app, http.MethodDelete, projectTaskPath("PRJ-1", "task--TSK-A@rela"), "")
		if rec.Code != http.StatusForbidden {
			t.Errorf("DELETE = %d, want 403: %s", rec.Code, rec.Body)
		}
		requireMember(t, app, "TSK-A", "PRJ-1", true)
		requireDenied(t, sink, notRemovable)
	})
	t.Run("edit a member", func(t *testing.T) {
		app, _ := caldavMembershipApp(t, acl.RelationGrant{Create: &no, Remove: &no}, false)
		rec := doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-1", "task--TSK-A@rela"),
			caldavDynamicBody("task--TSK-A@rela", "renamed"))
		if rec.Code >= http.StatusBadRequest {
			t.Errorf("PUT = %d: %s", rec.Code, rec.Body)
		}
		requireTaskState(t, app, "TSK-A", "renamed", "todo")
		requireMember(t, app, "TSK-A", "PRJ-1", true)
	})
	t.Run("allowed create", func(t *testing.T) {
		app, _ := caldavMembershipApp(t, acl.RelationGrant{}, false)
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

// refusingTrigger is a relation trigger that refuses every new edge of relType.
func refusingTrigger(t *testing.T, meta *metamodel.Metamodel, relType string) []triggers.Rule {
	t.Helper()
	rules, err := triggers.Parse([]byte(`
triggers:
  refuse:
    on: {relation_created: `+relType+`}
    outputs:
      - check: {where: "title=never", message: refused by trigger, severity: error}
`), meta)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// noEdgeRule is a write-enforced validation rule that refuses every relType
// edge from an entity of typ, before the edge is written.
func noEdgeRule(t *testing.T, typ, relType string) []metamodel.ValidationRule {
	t.Helper()
	m, err := metamodel.Parse([]byte(`
entities:
  ` + typ + `: {label: A, id_type: manual, properties: {title: {type: string}}}
relations:
  ` + relType + `: {from: [` + typ + `], to: [` + typ + `]}
validations:
  - name: no-edge
    description: refused by rule
    entity_type: ` + typ + `
    enforce: write
    when: ["title!=never"]
    then_condition: "not related(entity, '` + relType + `')"
`))
	if err != nil {
		t.Fatal(err)
	}
	return m.Validations
}

// TestCalDAV_CreateRunsRelationChecks pins that a to-do created in a
// collection raises relation_created for its membership and meets the
// write-enforced rules. A rule refuses before the edge is written, so the
// to-do is removed. The in-memory store cannot roll back the edge a trigger
// refused, and the non-cascading delete then keeps the to-do.
func TestCalDAV_CreateRunsRelationChecks(t *testing.T) {
	put := func(app *App) string {
		rec := doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-1", "NEW"), caldavDynamicBody("NEW", "new"))
		if rec.Code < http.StatusBadRequest {
			t.Errorf("PUT = %d, want a refusal", rec.Code)
		}
		return rec.Body.String()
	}
	t.Run("trigger", func(t *testing.T) {
		meta := caldavDynamicAppWith(t, nil, nil).State().Meta
		app, _ := caldavMembershipApp(t, acl.RelationGrant{}, true,
			appbuildtest.WithTriggers(refusingTrigger(t, meta, "belongs-to")))
		if body := put(app); !strings.Contains(body, "refused by trigger") {
			t.Errorf("body = %s, want the trigger's message", body)
		}
	})
	t.Run("write rule", func(t *testing.T) {
		app, _ := caldavMembershipAppWith(t, acl.RelationGrant{}, true, func(m *metamodel.Metamodel) {
			m.Validations = noEdgeRule(t, "task", "belongs-to")
		})
		before := countStoredTasks(t, app)
		if body := put(app); !strings.Contains(body, "no-edge") {
			t.Errorf("body = %s, want the rule's name", body)
		}
		if after := countStoredTasks(t, app); after != before {
			t.Errorf("tasks %d -> %d, want the new to-do removed", before, after)
		}
	})
}

// TestCalDAV_RefusedJoin pins TKT-QU9PARY: a PUT that adds a to-do to a
// collection answers 403 for every refusal, with one body, so a moving client
// does not go on to delete the to-do from its old collection. A PUT of a
// member is an edit, also from a href that has no alias yet.
func TestCalDAV_RefusedJoin(t *testing.T) {
	no := false
	refusedBody := "this to-do cannot be added to this collection"
	t.Run("a bound", func(t *testing.T) {
		app, _ := caldavMembershipAppWith(t, acl.RelationGrant{}, false, func(meta *metamodel.Metamodel) {
			one := 1
			def := meta.Relations["belongs-to"]
			def.MaxIncoming = &one
			meta.Relations["belongs-to"] = def
		})
		rec := doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-1", "task--TSK-B@rela"),
			caldavDynamicBody("task--TSK-B@rela", "loose"))
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), refusedBody) {
			t.Errorf("PUT = %d %q, want 403 with the refused-join body", rec.Code, rec.Body)
		}
		requireMember(t, app, "TSK-B", "PRJ-1", false)
	})
	t.Run("a relation rule", func(t *testing.T) {
		app, _ := caldavMembershipApp(t, acl.RelationGrant{Create: &no}, false)
		rec := doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-2", "task--TSK-A@rela"),
			caldavDynamicBody("task--TSK-A@rela", "member"))
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), refusedBody) {
			t.Errorf("PUT = %d %q, want 403 with the refused-join body", rec.Code, rec.Body)
		}
		requireMember(t, app, "TSK-A", "PRJ-1", true)
		requireMember(t, app, "TSK-A", "PRJ-2", false)
	})
	t.Run("a member under a new href", func(t *testing.T) {
		app, _ := caldavMembershipApp(t, acl.RelationGrant{Create: &no}, false)
		rec := doCalDAV(t, app, http.MethodPut, projectTaskPath("PRJ-1", "client-href"),
			caldavDynamicBody("task--TSK-A@rela", "renamed"))
		if rec.Code >= http.StatusBadRequest {
			t.Errorf("PUT = %d: %s", rec.Code, rec.Body)
		}
		requireTaskState(t, app, "TSK-A", "renamed", "todo")
		requireMember(t, app, "TSK-A", "PRJ-1", true)
		requireMember(t, app, "TSK-A", "PRJ-2", false)
	})
	t.Run("a stale edit does not move the to-do back", func(t *testing.T) {
		app, _ := caldavMembershipApp(t, acl.RelationGrant{}, false)
		path := projectTaskPath("PRJ-1", "client-href")
		if rec := doCalDAV(t, app, http.MethodPut, path, caldavDynamicBody("task--TSK-A@rela", "first")); rec.Code >= 400 {
			t.Fatalf("first PUT = %d: %s", rec.Code, rec.Body)
		}
		ctx := context.Background()
		if err := app.store.DeleteRelation(ctx, entity.RelationKey{From: "TSK-A", Type: "belongs-to", To: "PRJ-1"}); err != nil {
			t.Fatal(err)
		}
		if _, err := app.store.CreateRelation(ctx, entity.RelationKey{From: "TSK-A", Type: "belongs-to", To: "PRJ-2"}, nil); err != nil {
			t.Fatal(err)
		}
		rec := doCalDAV(t, app, http.MethodPut, path, caldavDynamicBody("task--TSK-A@rela", "stale"))
		if rec.Code >= http.StatusBadRequest {
			t.Errorf("PUT = %d, want the stored to-do served back: %s", rec.Code, rec.Body)
		}
		requireMember(t, app, "TSK-A", "PRJ-2", true)
		requireMember(t, app, "TSK-A", "PRJ-1", false)
	})
}
