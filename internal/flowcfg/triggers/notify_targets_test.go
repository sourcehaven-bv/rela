package triggers

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// watchSchema is the watcher setup of TKT-OQQ48UH: an assignment stored
// person -> task and a watch relation stored task -> person.
const watchSchema = `
version: "1"
piles:
  notifications: {name: Notifications, read_state: true, reasons: {assigned: assigned you, commented: commented}}
entities:
  task:
    label: Task
    id_prefix: "TASK-"
    properties: {status: {type: string}}
  person:
    label: Person
    id_prefix: "P-"
    properties: {name: {type: string}}
  team:
    label: Team
    id_prefix: "TEAM-"
    properties: {name: {type: string}}
relations:
  responsible-for: {from: [person], to: [task], inverse: {id: assignee-of}}
  watched-by: {from: [task], to: [person]}
  owned-by-team: {from: [task], to: [team]}
`

const watchFlows = `
triggers:
  task-status:
    on: {entity: task, property: status}
    outputs:
      - notify: {pile: notifications, to: [{via: assignee-of}, {via: watched-by}]}
  assigned:
    on: {entity: person, relation_created: responsible-for}
    outputs:
      - notify: {pile: notifications, reason: assigned, about: target, to: {end: source}}
  commented:
    on: {entity: task, commented: true}
    outputs:
      - notify: {pile: notifications, reason: commented, to: [{via: assignee-of}, {via: watched-by}]}
`

func watchEngine(t *testing.T, flows string, opts ...Option) (*Engine, error) {
	t.Helper()
	meta := mustMeta(t, watchSchema)
	return New(meta, mustParse(t, meta, flows), opts...)
}

func TestEngine_NotifyRelationRecipients(t *testing.T) {
	e, err := watchEngine(t, watchFlows, WithPersonType("person"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	task := &entity.Entity{ID: "TASK-1", Type: "task", Properties: map[string]any{"status": "done"}}
	old := &entity.Entity{ID: "TASK-1", Type: "task", Properties: map[string]any{"status": "open"}}

	got := e.Process(ctx, Event{Type: EventEntityUpdated, Entity: task, OldEntity: old}).Notifications
	want := []NotificationToSend{{Pile: "notifications", AutomationName: "task-status", Recipients: []RecipientSource{
		{Hops: []NotifyHop{{Relation: "responsible-for", Incoming: true, Target: "person"}}},
		{Hops: []NotifyHop{{Relation: "watched-by", Target: "person"}}},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("status change: Notifications = %+v, want %+v", got, want)
	}

	person := &entity.Entity{ID: "P-1", Type: "person"}
	rel := entity.NewRelation("P-1", "responsible-for", "TASK-1")
	got = e.Process(ctx, Event{Type: EventRelationCreated, Entity: person, OldEntity: person, Relation: rel}).Notifications
	want = []NotificationToSend{{Pile: "notifications", Reason: "assigned", AutomationName: "assigned",
		AboutID: "TASK-1", Recipients: []RecipientSource{{Owners: []string{"P-1"}}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("assignment: Notifications = %+v, want %+v", got, want)
	}
}

func TestEngine_CommentedEvent(t *testing.T) {
	e, err := watchEngine(t, watchFlows)
	if err != nil {
		t.Fatal(err)
	}
	if !e.WatchesComments("task") {
		t.Fatal("WatchesComments = false with a commented trigger")
	}
	ctx := context.Background()
	task := &entity.Entity{ID: "TASK-1", Type: "task", Properties: map[string]any{"status": "open"}}

	got := e.Process(ctx, Event{Type: EventCommentAdded, Entity: task, OldEntity: task}).Notifications
	if len(got) != 1 || got[0].AutomationName != "commented" || len(got[0].Recipients) != 2 {
		t.Fatalf("comment: Notifications = %+v, want the commented trigger with two sources", got)
	}
	if got := e.Process(ctx, Event{Type: EventEntityCreated, Entity: task}).Notifications; len(got) != 0 {
		t.Fatalf("create fired %+v, want nothing", got)
	}
	person := &entity.Entity{ID: "P-1", Type: "person"}
	if got := e.Process(ctx, Event{Type: EventCommentAdded, Entity: person}).Notifications; len(got) != 0 {
		t.Fatalf("comment on another type fired %+v, want nothing", got)
	}

	plain, err := watchEngine(t, `
triggers:
  a:
    on: {entity: task, created: true}
    outputs: [{notify: {pile: notifications, to: {via: watched-by}}}]
`)
	if err != nil {
		t.Fatal(err)
	}
	if plain.WatchesComments("task") {
		t.Fatal("WatchesComments = true without a commented trigger")
	}
}

func TestEngine_NotifyPersonTypeLoadErrors(t *testing.T) {
	for _, tc := range []struct{ name, flows, want string }{
		{"path ends on another type", `
triggers:
  a:
    on: {entity: task, created: true}
    outputs: [{notify: {pile: notifications, to: {via: owned-by-team}}}]
`, `reaches "team", but the recipients must be "person" records`},
		{"end is never a person", `
triggers:
  a:
    on: {entity: person, relation_created: responsible-for}
    outputs: [{notify: {pile: notifications, to: {end: target}}}]
`, "`to.end: target` of \"responsible-for\" is never a \"person\" record"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := watchEngine(t, tc.flows); err != nil {
				t.Fatalf("without a person type the rule must load: %v", err)
			}
			_, err := watchEngine(t, tc.flows, WithPersonType("person"))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestEngine_NotifyAbstractPersonType(t *testing.T) {
	const schema = `
version: "1"
piles:
  notifications: {name: Notifications, read_state: true}
entities:
  task:
    label: Task
    id_prefix: "TASK-"
    properties: {status: {type: string}}
  member:
    abstract: true
    label: Member
    properties: {name: {type: string}}
  employee:
    extends: member
    label: Employee
    id_prefix: "EMP-"
relations:
  responsible-for: {from: [member], to: [task]}
  watched-by: {from: [task], to: [employee]}
`
	const flows = `
triggers:
  a:
    on: {entity: task, created: true}
    outputs: [{notify: {pile: notifications, to: [{via: watched-by}]}}]
  b:
    on: {entity: member, relation_created: responsible-for}
    outputs: [{notify: {pile: notifications, about: target, to: {end: source}}}]
`
	meta := mustMeta(t, schema)
	for _, personType := range []string{"member", "employee"} {
		if _, err := New(meta, mustParse(t, meta, flows), WithPersonType(personType)); err != nil {
			t.Errorf("person type %q: %v", personType, err)
		}
	}
}

func TestEngine_CommentedScope(t *testing.T) {
	e, err := watchEngine(t, `
triggers:
  open-only:
    on: {entity: task, commented: true, when: "entity.status == 'open'"}
    outputs: [{notify: {pile: notifications, to: {via: watched-by}}}]
`)
	if err != nil {
		t.Fatal(err)
	}
	if !e.WatchesComments("task") || e.WatchesComments("person") {
		t.Fatal("WatchesComments must hold for task only")
	}
	ctx := context.Background()
	for _, tc := range []struct {
		status string
		fires  bool
	}{{"open", true}, {"done", false}} {
		task := &entity.Entity{ID: "TASK-1", Type: "task", Properties: map[string]any{"status": tc.status}}
		got := e.Process(ctx, Event{Type: EventCommentAdded, Entity: task, OldEntity: task}).Notifications
		if (len(got) == 1) != tc.fires {
			t.Errorf("status %s: Notifications = %+v, want fired=%v", tc.status, got, tc.fires)
		}
	}
}
