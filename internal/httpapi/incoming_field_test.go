package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// incomingFieldYAML has relations that end at a task: `assigned` has an
// inverse, `watches` has none, `mentors` starts at two types, and `signs` is
// owned by a face of its source.
const incomingFieldYAML = `
entities:
  task:
    label: Task
    id_prefix: TSK
    properties:
      title: { type: string }
  person:
    label: Person
    id_prefix: PER
    properties:
      title: { type: string }
      status: { type: string }
  team:
    label: Team
    id_prefix: TEAM
    properties:
      title: { type: string }
  policy:
    label: Policy
    id_prefix: POL
    faces:
      draft: {}
      published: {}
    properties:
      title: { type: string }
relations:
  assigned:
    label: Assigned to
    from: [person]
    to: [task]
    inverse: { id: assignee, label: Owner }
  watches:
    label: Watches
    from: [person]
    to: [task]
  mentors:
    label: Mentors
    from: [person, team]
    to: [task]
    inverse: { id: mentored-by }
  owned:
    label: Owns
    from: [person]
    to: [task]
    max_incoming: 1
    inverse: { id: owned-by }
  signs:
    label: Signs
    from: [policy]
    to: [task]
    scope: content
    inverse: { id: signed-by }
`

// incomingFieldApp seeds TSK-1, assigned to PER-1 when assigned is set, and
// PER-2 for an add. Alice holds role "r" of p.
func incomingFieldApp(t *testing.T, p *acl.Policy, assigned bool) (*App, *acl.Declarative) {
	t.Helper()
	meta, err := metamodel.Parse([]byte(incomingFieldYAML))
	if err != nil {
		t.Fatalf("parse metamodel: %v", err)
	}
	return facedAppWith(t, meta, store.WorldScope{}, func(st store.Store) *acl.Declarative {
		for _, e := range []*entity.Entity{
			{ID: "TSK-1", Type: "task", Properties: map[string]any{"title": "Task"}},
			{ID: "PER-1", Type: "person", Properties: map[string]any{"title": "SECRET-PERSON", "status": "active"}},
			{ID: "PER-2", Type: "person", Properties: map[string]any{"title": "Second", "status": "gone"}},
		} {
			if err := st.CreateEntity(t.Context(), e); err != nil {
				t.Fatal(err)
			}
		}
		if assigned {
			k := entity.RelationKey{From: "PER-1", Type: "assigned", To: "TSK-1"}
			if _, err := st.CreateRelation(t.Context(), k, &store.RelationData{}); err != nil {
				t.Fatal(err)
			}
		}
		p.Assignments = map[string]string{"alice": "r"}
		return mustNewACL(t, p, st)
	})
}

// incomingField builds an incoming field on relation for TSK-1 as alice.
func incomingField(t *testing.T, app *App, d *acl.Declarative, relation string) SectionFieldData {
	t.Helper()
	ctx := asAlice(t, d, httptest.NewRequest(http.MethodGet, "/", http.NoBody)).Context()
	sections := app.views.buildSections(ctx, []ViewSection{{
		Source: "entry", Display: "properties",
		Fields: []dataentryconfig.ViewSectionField{
			{Relation: relation, Direction: dataentryconfig.DirectionIncoming},
		},
	}}, &viewResult{Entry: &entity.Entity{ID: "TSK-1", Type: "task", Properties: map[string]any{"title": "Task"}}})
	f := sections[0].Fields[0]
	if f.Creatable == nil || f.Removable == nil {
		t.Fatalf("incoming field without verdicts: %+v", f)
	}
	return f
}

// patchTask sends body as a PATCH of TSK-1 by alice, the write the SPA makes.
func patchTask(t *testing.T, app *App, d *acl.Declarative, body string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/tasks/TSK-1", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.write.handleV1UpdateEntity(rec, asAlice(t, d, req), "task", "tasks", "TSK-1")
	return rec.Code
}

// TestIncomingField_VerdictsMatchTheWrite pins creatable and removable against
// the PATCH they predict, under real policies: true means the write succeeds,
// false that it is a 403.
func TestIncomingField_VerdictsMatchTheWrite(t *testing.T) {
	read := []string{"task", "person"}
	for _, tc := range []struct {
		name           string
		policy         acl.Policy
		create, remove bool
	}{
		{
			name: "a writer of the source type",
			policy: acl.Policy{Roles: map[string]acl.RoleDef{"r": {
				Read: read, Create: []string{"person"}, Update: []string{"person"}, Delete: []string{"person"},
			}}},
			create: true, remove: true,
		},
		{
			name:   "a reader",
			policy: acl.Policy{Roles: map[string]acl.RoleDef{"r": {Read: read}}},
		},
		{
			name: "a writer of the task only",
			policy: acl.Policy{Roles: map[string]acl.RoleDef{"r": {
				Read: read, Create: []string{"task"}, Update: []string{"task"}, Delete: []string{"task"},
			}}},
		},
		{
			name: "a relation grant without a type grant",
			policy: acl.Policy{
				Roles: map[string]acl.RoleDef{"r": {Read: read, Permissions: []string{"assign"}}},
				RelationWriteGrants: map[string]acl.RelationWriteGrant{
					"assigned": {Create: "assign", Delete: "assign"},
				},
			},
			create: true, remove: true,
		},
		{
			name: "a relation grant the role does not hold",
			policy: acl.Policy{
				Roles: map[string]acl.RoleDef{"r": {Read: read}},
				RelationWriteGrants: map[string]acl.RelationWriteGrant{
					"assigned": {Create: "assign", Delete: "assign"},
				},
			},
		},
		{
			name: "a relation grant for create alone",
			policy: acl.Policy{
				Roles:               map[string]acl.RoleDef{"r": {Read: read, Permissions: []string{"assign"}}},
				RelationWriteGrants: map[string]acl.RelationWriteGrant{"assigned": {Create: "assign"}},
			},
			create: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, d := incomingFieldApp(t, &tc.policy, true)
			f := incomingField(t, app, d, "assigned")
			if len(f.Targets) != 1 || f.Targets[0].ID != "PER-1" {
				t.Fatalf("targets = %+v, want PER-1", f.Targets)
			}
			if *f.Creatable != tc.create || *f.Removable != tc.remove {
				t.Errorf("creatable, removable = %v, %v, want %v, %v", *f.Creatable, *f.Removable, tc.create, tc.remove)
			}
			for op, allowed := range map[string]bool{
				`{"relations":{"assignee":{"add":[{"type":"person","id":"PER-2"}]}}}`:    tc.create,
				`{"relations":{"assignee":{"remove":[{"type":"person","id":"PER-1"}]}}}`: tc.remove,
			} {
				want := http.StatusForbidden
				if allowed {
					want = http.StatusOK
				}
				if code := patchTask(t, app, d, op); code != want {
					t.Errorf("PATCH %s = %d, want %d", op, code, want)
				}
			}
			empty, dEmpty := incomingFieldApp(t, &tc.policy, false)
			f = incomingField(t, empty, dEmpty, "assigned")
			if len(f.Targets) != 0 || *f.Creatable != tc.create || *f.Removable != tc.remove {
				t.Errorf("without edges: targets %v, creatable %v, removable %v", f.Targets, *f.Creatable, *f.Removable)
			}
		})
	}
}

// TestIncomingField_UnreadableSource: a source the reader may not read is not
// shown, and the verdicts are those of a task without it.
func TestIncomingField_UnreadableSource(t *testing.T) {
	policy := func() *acl.Policy {
		return &acl.Policy{Roles: map[string]acl.RoleDef{"r": {Read: []string{"task"}}}}
	}
	app, d := incomingFieldApp(t, policy(), true)
	hidden := incomingField(t, app, d, "assigned")
	app, d = incomingFieldApp(t, policy(), false)
	absent := incomingField(t, app, d, "assigned")
	a, err := json.Marshal(v1.SectionField(hidden))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v1.SectionField(absent))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Errorf("a hidden source changes the field:\n%s\n%s", a, b)
	}
	if strings.Contains(string(a), "PER-1") || strings.Contains(string(a), "SECRET") {
		t.Errorf("hidden source leaked: %s", a)
	}
	for _, want := range []string{`"direction":"incoming"`, `"creatable":false`, `"removable":false`, `"label":"Owner"`} {
		if !strings.Contains(string(a), want) {
			t.Errorf("wire %s misses %s", a, want)
		}
	}
}

// TestIncomingField_HiddenSourceBesideReadable: with one readable and one
// hidden source, the whole field is the same as without the hidden one. The
// hidden source is one alice may not remove, so judging it would show.
func TestIncomingField_HiddenSourceBesideReadable(t *testing.T) {
	field := func(hidden bool) string {
		app, d := incomingFieldApp(t, &acl.Policy{Roles: map[string]acl.RoleDef{"r": {
			Read: []string{"task", "person"}, Create: []string{"person"}, Delete: []string{"person"},
		}}}, false)
		seedIncoming(t, app, "PER-1", "mentors")
		if hidden {
			if err := app.store.CreateEntity(t.Context(), &entity.Entity{
				ID: "TEAM-1", Type: "team", Properties: map[string]any{"title": "SECRET-TEAM"},
			}); err != nil {
				t.Fatal(err)
			}
			seedIncoming(t, app, "TEAM-1", "mentors")
		}
		f := incomingField(t, app, d, "mentors")
		if len(f.Targets) != 1 || f.Targets[0].ID != "PER-1" || !*f.Removable {
			t.Errorf("hidden=%v: targets %+v, removable %v, want PER-1 and true", hidden, f.Targets, *f.Removable)
		}
		b, err := json.Marshal(v1.SectionField(f))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if with, without := field(true), field(false); with != without {
		t.Errorf("a hidden source changes the field:\n%s\n%s", with, without)
	}
}

// seedIncoming stores an edge of relType from the entity from to TSK-1.
func seedIncoming(t *testing.T, app *App, from, relType string) {
	t.Helper()
	k := entity.RelationKey{From: from, Type: relType, To: "TSK-1"}
	if _, err := app.store.CreateRelation(t.Context(), k, &store.RelationData{}); err != nil {
		t.Fatal(err)
	}
}

// TestIncomingField_FullFieldIsReplacedInOnePatch: the verdicts cover
// permission, not max_incoming. On a full field an add alone is refused, and
// a remove and an add in one PATCH replace the source.
func TestIncomingField_FullFieldIsReplacedInOnePatch(t *testing.T) {
	app, d := incomingFieldApp(t, &acl.Policy{Roles: map[string]acl.RoleDef{"r": {
		Read: []string{"task", "person"}, Create: []string{"person"}, Delete: []string{"person"},
	}}}, false)
	seedIncoming(t, app, "PER-1", "owned")
	if f := incomingField(t, app, d, "owned"); !*f.Creatable || !*f.Removable {
		t.Fatalf("creatable, removable = %v, %v, want true", *f.Creatable, *f.Removable)
	}
	source := func() string {
		f := incomingField(t, app, d, "owned")
		ids := make([]string, 0, len(f.Targets))
		for _, s := range f.Targets {
			ids = append(ids, s.ID)
		}
		return strings.Join(ids, ",")
	}
	const add = `"add":[{"type":"person","id":"PER-2"}]`
	if code := patchTask(t, app, d, `{"relations":{"owned-by":{`+add+`}}}`); code != http.StatusUnprocessableEntity {
		t.Errorf("add on a full field = %d, want 422", code)
	}
	if got := source(); got != "PER-1" {
		t.Errorf("sources after the refused add = %s, want PER-1", got)
	}
	if code := patchTask(t, app, d,
		`{"relations":{"owned-by":{`+add+`,"remove":[{"id":"PER-1"}]}}}`); code != http.StatusOK {
		t.Errorf("replace = %d, want 200", code)
	}
	if got := source(); got != "PER-2" {
		t.Errorf("sources after the replace = %s, want PER-2", got)
	}
}

// TestIncomingField_UndecidableIsFalse: without an inverse the PATCH cannot
// name the relation, a grant on one of two source types does not cover the
// other, and the field cannot show a content-scoped edge from a type with
// faces, so it offers no write of one either.
func TestIncomingField_UndecidableIsFalse(t *testing.T) {
	all := []string{"task", "person", "team", "policy@draft", "policy@published"}
	person := []string{"person", "policy@draft"}
	for _, tc := range []struct {
		relation string
		writable []string
		want     bool
	}{
		{"watches", all, false},
		{"mentors", person, false},
		{"mentors", all, true},
		{"signs", person, false},
		{"signs", all, false},
	} {
		t.Run(tc.relation+"/"+strings.Join(tc.writable, ","), func(t *testing.T) {
			app, d := incomingFieldApp(t, &acl.Policy{Roles: map[string]acl.RoleDef{"r": {
				Read: all, Create: tc.writable, Update: tc.writable, Delete: tc.writable,
			}}}, false)
			f := incomingField(t, app, d, tc.relation)
			if *f.Creatable != tc.want || *f.Removable != tc.want {
				t.Errorf("creatable, removable = %v, %v, want %v", *f.Creatable, *f.Removable, tc.want)
			}
		})
	}
}

// TestIncomingField_ConditionalGrant: a grant that holds for some persons
// only does not make an add certain, so it is not offered. The removal is
// judged on the sources shown.
func TestIncomingField_ConditionalGrant(t *testing.T) {
	policy, err := acl.LoadPolicyBytes([]byte(`
roles:
  r:
    read: [task, {type: person, when: "entity.status == 'active'"}]
    create: [person]
    delete: [person]
`))
	if err != nil {
		t.Fatal(err)
	}
	acltest.CompileRowConditions(t, policy)
	app, d := incomingFieldApp(t, policy, true)
	f := incomingField(t, app, d, "assigned")
	if *f.Creatable || !*f.Removable {
		t.Errorf("creatable, removable = %v, %v, want false, true", *f.Creatable, *f.Removable)
	}
	if code := patchTask(t, app, d,
		`{"relations":{"assignee":{"add":[{"type":"person","id":"PER-2"}]}}}`); code < http.StatusBadRequest {
		t.Errorf("add of a person outside the condition = %d, want a refusal", code)
	}
	if code := patchTask(t, app, d,
		`{"relations":{"assignee":{"remove":[{"type":"person","id":"PER-1"}]}}}`); code != http.StatusOK {
		t.Errorf("remove = %d, want 200", code)
	}
}

// TestIncomingField_AffordanceRefusal: the affordance gate alone refuses.
func TestIncomingField_AffordanceRefusal(t *testing.T) {
	writable := []string{"task", "person"}
	app, d := incomingFieldApp(t, &acl.Policy{Roles: map[string]acl.RoleDef{"r": {
		Read: writable, Create: writable, Update: writable, Delete: writable,
	}}}, true)
	setTestResolver(t, app, fakeResolver{rv: RelationVerdicts{Types: map[string]RelationVerdict{
		"assigned": {Creatable: false, Removable: false},
	}}})
	f := incomingField(t, app, d, "assigned")
	if *f.Creatable || *f.Removable {
		t.Errorf("creatable, removable = %v, %v, want false", *f.Creatable, *f.Removable)
	}
}

// instantStore is a store that answers point-in-time reads.
type instantStore struct{ store.Store }

func (instantStore) ReadsAtInstant() bool { return true }

// TestIncomingField_PastVersionIsNotWritable: an as-of read serves no write.
func TestIncomingField_PastVersionIsNotWritable(t *testing.T) {
	writable := []string{"task", "person"}
	app, d := incomingFieldApp(t, &acl.Policy{Roles: map[string]acl.RoleDef{"r": {
		Read: writable, Create: writable, Update: writable, Delete: writable,
	}}}, false)
	ctx := asAlice(t, d, httptest.NewRequest(http.MethodGet, "/", http.NoBody)).Context()
	e := &entity.Entity{ID: "TSK-1", Type: "task"}
	if c, r := incomingFieldVerdicts(ctx, app.views.affordances, e, "assigned", nil); !c || !r {
		t.Fatalf("current read = %v, %v, want true", c, r)
	}
	ctx, err := store.BindReadInstant(ctx, instantStore{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if c, r := incomingFieldVerdicts(ctx, app.views.affordances, e, "assigned", nil); c || r {
		t.Errorf("as-of read = %v, %v, want false", c, r)
	}
}

// TestIncomingField_OutgoingHasNoVerdicts: an outgoing field keeps its wire.
func TestIncomingField_OutgoingHasNoVerdicts(t *testing.T) {
	app := newTestAppV1(t)
	tkt := &entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "ticket"}}
	seedEntity(app, tkt)
	secs := relationFieldSection("Feature")
	secs[0].Fields[1].Direction = dataentryconfig.DirectionOutgoing
	f := app.views.buildSections(t.Context(), secs, &viewResult{Entry: tkt})[0].Fields[1]
	if f.Direction != "" || f.Creatable != nil || f.Removable != nil {
		t.Errorf("outgoing field = %+v", f)
	}
}
