package dataentrywire

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/script"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

const relationRulesSchema = `version: "1.0"
entities:
  ticket:
    label: Ticket
    id_type: manual
    properties:
      title: {type: string}
  policy:
    label: Policy
    plural: policies
    id_type: manual
    faces:
      draft: {}
      published: {}
    properties:
      title: {type: string}
      loud: {type: string, computed: 'entity.title .. "!"'}
      lines:
        type: rows
        rows:
          max: 10
          fields:
            item: {type: string}
          refs:
            item: guards
relations:
  blocks: {label: blocks, from: [ticket], to: [ticket]}
  relates: {label: relates, from: [ticket], to: [ticket]}
  covers: {label: covers, from: [policy], to: [ticket]}
  echoes: {label: echoes, from: [policy], to: [ticket]}
  cites: {label: cites, from: [policy], to: [ticket], properties: {note: {type: string}}}
  guards: {label: guards, from: [policy], to: [ticket]}
  warns: {label: warns, from: [policy], to: [ticket]}
`

// Nobody may add or remove blocks. covers may be added only from a policy
// titled "open", echoes by its computed value, guards and warns unless the
// title or the computed value is shut, and the note on cites written only from one. alice reads the draft face of a policy, bob every face.
const relationRulesPolicy = `roles:
  drafter:
    read: [ticket, "policy@draft"]
    create: [ticket, "policy@draft", "policy@published"]
    update: [ticket, "policy@draft", "policy@published"]
    delete: [ticket, "policy@draft", "policy@published"]
    relations: &rules
      ticket:
        - relation: blocks
          create: false
          remove: false
      policy:
        - relation: covers
          when: "entity.title == 'open'"
        - relation: echoes
          when: "entity.loud == 'open!'"
        - relation: cites
          fields: [{field: note}]
          when: "entity.title == 'open'"
        - relation: guards
          when: "entity.title ~= 'shut'"
        - relation: warns
          when: "entity.loud ~= 'shut!'"
  reader:
    read: [ticket, policy]
    create: [ticket, "policy@draft", "policy@published"]
    update: [ticket, "policy@draft", "policy@published"]
    delete: [ticket, "policy@draft", "policy@published"]
    relations: *rules
assignments:
  alice: drafter
  bob: reader
`

func relationRulesServices(t *testing.T) (*appbuild.Services, *audit.Memory) {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"entities", "relations", filepath.Join(".rela", "audit")} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{
		project.SchemaFile: relationRulesSchema, "acl.yaml": relationRulesPolicy,
		"app.yaml": "app:\n  name: Test\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover(root, fs)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	sink := audit.NewMemory()
	svc, err := appbuild.New(appbuild.Config{
		FS: fs, Paths: paths, ScriptEngine: script.NewEngine(), Audit: sink, DatabaseURL: backendtest.DSN(t),
	})
	if err != nil {
		t.Fatalf("appbuild.New: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	return svc, sink
}

func seedRow(t *testing.T, svc *appbuild.Services, typ, id string, face entity.Face, title string) {
	t.Helper()
	e := entity.New(id, typ)
	e.Face = face
	e.SetString("title", title)
	if typ == "policy" {
		e.SetString("loud", title+"!")
	}
	if err := svc.Store().CreateEntity(context.Background(), e); err != nil {
		t.Fatalf("seed %s: %v", id, err)
	}
}

func deniedRules(t *testing.T, svc *appbuild.Services, sink *audit.Memory) []audit.Record {
	t.Helper()
	recs, ok := backendtest.AuditRecords(t, svc)
	if !ok {
		recs = sink.Records()
	}
	var out []audit.Record
	for _, r := range recs {
		if r.Op == audit.OpDeniedWrite {
			out = append(out, r)
		}
	}
	return out
}

// TestRemoteMCP_RelationRules pins TKT-ZNS7V8 on the MCP server rela-server
// mounts: a relation type the caller's `relations:` rules close can be neither
// created nor deleted, each refusal is a denied-write record, and another type
// still works.
func TestRemoteMCP_RelationRules(t *testing.T) {
	svc, sink := relationRulesServices(t)
	ctx := context.Background()
	for _, id := range []string{"T-1", "T-2", "T-3"} {
		seedRow(t, svc, "ticket", id, "", id)
	}
	stored := entity.RelationKey{From: "T-1", Type: "blocks", To: "T-3"}
	if _, err := svc.Store().CreateRelation(ctx, stored, nil); err != nil {
		t.Fatal(err)
	}
	cs := aliceMCPSession(t, svc)
	call := func(tool, typ, to string) *mcpgo.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcpgo.CallToolParams{
			Name: tool, Arguments: map[string]any{"from": "T-1", "type": typ, "to": to},
		})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		return res
	}

	for i, tc := range []struct{ tool, to, rule string }{
		{"create_relation", "T-2", "relation-affordance:not-creatable:blocks"},
		{"delete_relation", "T-3", "relation-affordance:not-removable:blocks"},
	} {
		if res := call(tc.tool, "blocks", tc.to); !res.IsError {
			t.Errorf("%s succeeded: %s", tc.tool, toolText(res))
		}
		denied := deniedRules(t, svc, sink)
		if len(denied) != i+1 || !strings.Contains(denied[i].Summary, tc.rule) {
			t.Errorf("%s: denied-write records = %+v, want one more naming %s", tc.tool, denied, tc.rule)
		}
	}
	if _, err := svc.Store().GetRelation(ctx, stored); err != nil {
		t.Errorf("the stored edge: %v", err)
	}
	added := entity.RelationKey{From: "T-1", Type: "blocks", To: "T-2"}
	if _, err := svc.Store().GetRelation(ctx, added); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the refused edge: err = %v, want not found", err)
	}

	for _, tool := range []string{"create_relation", "delete_relation"} {
		if res := call(tool, "relates", "T-2"); res.IsError {
			t.Errorf("%s of an open type: %s", tool, toolText(res))
		}
	}
}

// TestRelationRules_ManagerAgreesWithWeb pins that the field-gated manager,
// the planner of proposed changes and the data-entry API give the same answer for an edge of a whole faced
// entity. A caller who cannot read a face gets the same refusal whether or not
// that face is stored.
func TestRelationRules_ManagerAgreesWithWeb(t *testing.T) {
	svc, _ := relationRulesServices(t)
	seedRow(t, svc, "ticket", "T-1", "", "target")
	seedRow(t, svc, "policy", "P-hidden-shut", "draft", "open")
	seedRow(t, svc, "policy", "P-hidden-shut", "published", "shut")
	seedRow(t, svc, "policy", "P-hidden-open", "draft", "open")
	seedRow(t, svc, "policy", "P-hidden-open", "published", "open")
	seedRow(t, svc, "policy", "P-draft-only", "draft", "open")
	seedRow(t, svc, "policy", "P-draft-shut", "draft", "shut")
	gated := entitymanager.FieldGated(svc.EntityManager())

	planner := relationPlanner(t, svc)

	for _, tc := range []struct {
		user, policy string
		allowed      bool
	}{
		{"alice", "P-hidden-shut", false},
		{"alice", "P-hidden-open", false},
		{"alice", "P-draft-only", false},
		{"alice", "P-draft-shut", false},
		{"bob", "P-hidden-shut", false},
		{"bob", "P-hidden-open", true},
		{"bob", "P-draft-only", true},
		{"bob", "P-draft-shut", false},
	} {
		t.Run(tc.user+" "+tc.policy, func(t *testing.T) {
			ctx := boundCtxFrom(context.Background(), t, svc, tc.user)
			key := entity.RelationKey{From: tc.policy, Type: "covers", To: "T-1"}
			_, planErr := planner.Plan(ctx, nil, entitymanager.ChangeOp{Kind: entitymanager.ChangeRelate, Relation: key})
			_, err := gated.CreateRelation(ctx, key, entity.RelationOptions{})
			if tc.allowed != (err == nil) {
				t.Errorf("manager: err = %v, want allowed = %v", err, tc.allowed)
			}
			if err != nil && !strings.Contains(err.Error(), "relation-affordance:not-creatable:covers") {
				t.Errorf("manager refused for another reason: %v", err)
			}
			if fmt.Sprint(planErr) != fmt.Sprint(err) {
				t.Errorf("a proposal answers %v, the write %v", planErr, err)
			}
			if err == nil {
				if cleanErr := svc.Store().DeleteRelation(context.Background(), key); cleanErr != nil {
					t.Fatal(cleanErr)
				}
			}

			if _, seedErr := svc.Store().CreateRelation(context.Background(), key, nil); seedErr != nil {
				t.Fatal(seedErr)
			}
			_, planErr = planner.Plan(ctx, nil, entitymanager.ChangeOp{Kind: entitymanager.ChangeUnrelate, Relation: key})
			err = gated.DeleteRelation(ctx, key)
			if tc.allowed != (err == nil) || fmt.Sprint(planErr) != fmt.Sprint(err) {
				t.Errorf("remove: the write answers %v, a proposal %v, want allowed = %v", err, planErr, tc.allowed)
			}
			if err != nil {
				if cleanErr := svc.Store().DeleteRelation(context.Background(), key); cleanErr != nil {
					t.Fatal(cleanErr)
				}
			}

			code, body := webCreateRelation(t, svc, tc.user, key)
			if tc.allowed != (code < http.StatusBadRequest) {
				t.Errorf("web: status %d, want allowed = %v: %s", code, tc.allowed, body)
			}
			if code >= http.StatusBadRequest && !strings.Contains(body, "relation-affordance:not-creatable:covers") {
				t.Errorf("web refused for another reason: %d %s", code, body)
			}
		})
	}
}

type noReservedIDs struct{}

func (noReservedIDs) HighestReserved(context.Context, store.Store, string) (int, error) {
	return 0, nil
}

// relationPlanner plans proposed changes on the store and policy of svc.
func relationPlanner(t *testing.T, svc *appbuild.Services) *entitymanager.Changesets {
	t.Helper()
	gate, err := appbuild.BuildFieldWriteGate(svc.Meta(), svc.Store(), svc.ACL())
	if err != nil {
		t.Fatal(err)
	}
	machines, err := transitions.CompileTransitions(svc.Meta())
	if err != nil {
		t.Fatal(err)
	}
	visible, err := entitymanager.NewAllowAllCopyVisibility(svc.Store())
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := entitymanager.New(entitymanager.Deps{
		Store: svc.Store(), Meta: svc.Meta(), Templater: svc.Templater(), Audit: audit.Nop{}, ACL: svc.ACL(),
		FieldGate: gate, Transitions: machines,
		AnchorGuard: entitymanager.NopAnchorGuard{}, ReservedIDs: noReservedIDs{},
		Copies: entitymanager.CopyDeps{ReadGate: entitymanager.AllowAllCopyReadGate{}, Visibility: visible},
	})
	if err != nil {
		t.Fatal(err)
	}
	planner, err := entitymanager.NewChangesets(mgr)
	if err != nil {
		t.Fatal(err)
	}
	return planner
}

// TestRelationRules_PlanFollowsEarlierChanges pins that a proposed edge is
// judged on its source as the earlier changes of the proposal leave it, as a
// live write after them would be.
func TestRelationRules_PlanFollowsEarlierChanges(t *testing.T) {
	svc, _ := relationRulesServices(t)
	seedRow(t, svc, "ticket", "T-1", "", "target")
	for _, title := range []string{"open", "shut"} {
		seedRow(t, svc, "policy", "P-"+title, "draft", title)
	}
	planner := relationPlanner(t, svc)
	create := func(id string, face entity.Face, title string) entitymanager.ChangeOp {
		return entitymanager.ChangeOp{
			Kind: entitymanager.ChangeCreate, Type: "policy",
			Ref: entity.Ref{ID: id, Face: face}, Values: map[string]any{"title": title},
		}
	}
	patch := func(id, title string) entitymanager.ChangeOp {
		op := create(id, "draft", title)
		op.Kind, op.Type = entitymanager.ChangePatch, ""
		return op
	}
	for name, tc := range map[string]struct {
		user, policy string
		earlier      entitymanager.ChangeOp
		allowed      bool
	}{
		"patched to open":             {"bob", "P-shut", patch("P-shut", "open"), true},
		"patched to shut":             {"bob", "P-open", patch("P-open", "shut"), false},
		"new open row":                {"bob", "P-new", create("P-new", "draft", "open"), true},
		"new shut row":                {"bob", "P-new", create("P-new", "draft", "shut"), false},
		"new row, face may be hidden": {"alice", "P-new", create("P-new", "draft", "open"), false},
		"new face of a shut row":      {"bob", "P-shut", create("P-shut", "published", "open"), false},
		"new shut face":               {"bob", "P-open", create("P-open", "published", "shut"), false},
		"new open face":               {"bob", "P-open", create("P-open", "published", "open"), true},
		"new face the caller cannot read": {
			"alice", "P-open", create("P-open", "published", "open"), false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := boundCtxFrom(context.Background(), t, svc, tc.user)
			first, err := planner.Plan(ctx, nil, tc.earlier)
			if err != nil {
				t.Fatalf("the earlier change: %v", err)
			}
			first.Op.Seq = 1
			for _, rel := range []string{"covers", "echoes"} {
				_, err = planner.Plan(ctx, []entitymanager.ChangeOp{first.Op}, entitymanager.ChangeOp{
					Kind:     entitymanager.ChangeRelate,
					Relation: entity.RelationKey{From: tc.policy, Type: rel, To: "T-1"},
				})
				if tc.allowed != (err == nil) {
					t.Errorf("%s: err = %v, want allowed = %v", rel, err, tc.allowed)
				}
				if err != nil && !strings.Contains(err.Error(), "relation-affordance:not-creatable:"+rel) {
					t.Errorf("%s: refused for another reason: %v", rel, err)
				}
			}
		})
	}
}

// TestRelationRules_PlanJudgesTheLastCreate pins that a face the changeset
// creates twice is judged by its last create and the patches on it only.
func TestRelationRules_PlanJudgesTheLastCreate(t *testing.T) {
	svc, _ := relationRulesServices(t)
	seedRow(t, svc, "ticket", "T-1", "", "target")
	planner := relationPlanner(t, svc)
	ctx := boundCtxFrom(context.Background(), t, svc, "bob")
	ref := entity.Ref{ID: "P-new", Face: "draft"}
	op := func(kind entitymanager.ChangeKind, title string) entitymanager.ChangeOp {
		planned, err := planner.Plan(ctx, nil, entitymanager.ChangeOp{
			Kind: entitymanager.ChangeCreate, Type: "policy", Ref: ref, Values: map[string]any{"title": title},
		})
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		planned.Op.Kind = kind
		return planned.Op
	}
	shut, open, patch := op(entitymanager.ChangeCreate, "shut"), op(entitymanager.ChangeCreate, "open"),
		op(entitymanager.ChangePatch, "shut")
	shut.Seq, open.Seq, patch.Seq, patch.Origin = 1, 2, 3, 1
	open.AddsFace, patch.Type = false, ""
	earlier := []entitymanager.ChangeOp{shut, open, patch}
	for _, rel := range []string{"covers", "echoes"} {
		_, err := planner.Plan(ctx, earlier, entitymanager.ChangeOp{
			Kind: entitymanager.ChangeRelate, Relation: entity.RelationKey{From: "P-new", Type: rel, To: "T-1"},
		})
		if err != nil {
			t.Errorf("%s: the last create is open, but: %v", rel, err)
		}
	}
}

// TestRelationRules_NewFaceJudgesStoredFaces pins that a linked create of a
// new face of an existing entity is judged on the stored face too.
func TestRelationRules_NewFaceJudgesStoredFaces(t *testing.T) {
	svc, _ := relationRulesServices(t)
	seedRow(t, svc, "ticket", "T-1", "", "target")
	gated := entitymanager.FieldGated(svc.EntityManager())
	ctx := boundCtxFrom(context.Background(), t, svc, "bob")
	for id, want := range map[string]bool{"open": true, "shut": false} {
		seedRow(t, svc, "policy", "P-"+id, "draft", id)
		e := entity.New("", "policy")
		e.SetString("title", "open")
		_, err := entitymanager.CreateLinked(ctx, gated, entitymanager.LinkedCreate{
			Entity: e, Options: entity.CreateOptions{ID: "P-" + id, Face: "published"},
			RelateType: "covers", RelateTo: "T-1",
		})
		if want != (err == nil) {
			t.Errorf("stored draft %q: err = %v, want allowed = %v", id, err, want)
		}
		if err != nil && !strings.Contains(err.Error(), "relation-affordance:not-creatable:covers") {
			t.Errorf("refused for another reason: %v", err)
		}
	}
}

// TestRelationRules_TemplateDefaultsAreJudged pins that the rules judge a new
// source with the values its template fills in, before anything is written.
func TestRelationRules_TemplateDefaultsAreJudged(t *testing.T) {
	svc, _ := relationRulesServices(t)
	dir := filepath.Join(svc.Paths().Root, "templates", "entities")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "policy.md"), []byte("---\ntitle: shut\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	seedRow(t, svc, "ticket", "T-1", "", "target")
	gated := entitymanager.FieldGated(svc.EntityManager())
	ctx := boundCtxFrom(context.Background(), t, svc, "bob")
	opts := entity.CreateOptions{ID: "P-1", Face: "draft"}
	linked := func(e *entity.Entity) entitymanager.LinkedCreate {
		return entitymanager.LinkedCreate{Entity: e, Options: opts, RelateType: "covers", RelateTo: "T-1"}
	}
	for name, create := range map[string]func(*entity.Entity) error{
		"check": func(e *entity.Entity) error { return entitymanager.CheckLinkedRelation(ctx, gated, linked(e)) },
		"linked": func(e *entity.Entity) error {
			_, err := entitymanager.CreateLinked(ctx, gated, linked(e))
			return err
		},
		"batch": func(e *entity.Entity) error {
			_, err := entitymanager.CreateBatch(ctx, gated, entitymanager.Batch{
				Entities: []entitymanager.BatchEntity{{Entity: e, Options: opts}},
				Relations: []entitymanager.BatchRelation{{
					From: entitymanager.BatchEnd{Index: 0}, Type: "covers", To: entitymanager.BatchEnd{ID: "T-1"},
				}},
			})
			return err
		},
	} {
		err := create(entity.New("", "policy"))
		if err == nil || !strings.Contains(err.Error(), "relation-affordance:not-creatable:covers") {
			t.Errorf("%s: err = %v, want the rule's refusal", name, err)
		}
		if n, cErr := svc.Store().CountEntities(ctx, store.EntityQuery{
			Type: "policy", Faces: store.AllFaces(),
		}); cErr != nil || n != 0 {
			t.Errorf("%s: %d policies stored (%v), want none", name, n, cErr)
		}
	}
	open := entity.New("", "policy")
	open.SetString("title", "open")
	byComputed := linked(open)
	byComputed.RelateType = "echoes"
	if err := entitymanager.CheckLinkedRelation(ctx, gated, byComputed); err != nil {
		t.Errorf("a computed value the rule allows: %v", err)
	}
	if _, err := entitymanager.CreateLinked(ctx, gated, linked(open)); err != nil {
		t.Errorf("a title the rule allows: %v", err)
	}
}

// TestRelationRules_FieldOfHiddenFace pins RR-0AGKV9N: a write of a relation
// field gives a caller who cannot read a face the same refusal whatever that
// face stores.
func TestRelationRules_FieldOfHiddenFace(t *testing.T) {
	svc, _ := relationRulesServices(t)
	seedRow(t, svc, "ticket", "T-1", "", "target")
	gated := entitymanager.FieldGated(svc.EntityManager())
	for _, hidden := range []string{"open", "shut"} {
		id := "P-" + hidden
		seedRow(t, svc, "policy", id, "draft", "open")
		seedRow(t, svc, "policy", id, "published", hidden)
		key := entity.RelationKey{From: id, Type: "cites", To: "T-1"}
		if _, err := svc.Store().CreateRelation(context.Background(), key, nil); err != nil {
			t.Fatal(err)
		}
		for user, allowed := range map[string]bool{"alice": false, "bob": hidden == "open"} {
			_, err := gated.UpdateRelation(boundCtxFrom(context.Background(), t, svc, user), key,
				entity.RelationOptions{Properties: map[string]any{"note": user}})
			if allowed != (err == nil) {
				t.Errorf("%s, published %q: err = %v, want allowed = %v", user, hidden, err, allowed)
			}
			if err != nil && !strings.Contains(err.Error(), "relation-affordance:meta-read-only:cites.note") {
				t.Errorf("%s, published %q: refused for another reason: %v", user, hidden, err)
			}
		}
	}
}

func webCreateRelation(
	t *testing.T, svc *appbuild.Services, user string, key entity.RelationKey,
) (code int, body string) {
	t.Helper()
	return webPost(t, svc, user, "/api/v1/policies/"+key.From+"/relations/"+key.Type, `{"id":"`+key.To+`"}`)
}

func webPost(t *testing.T, svc *appbuild.Services, user, path, body string) (code int, out string) {
	t.Helper()
	resolver, err := httpapi.ResolverFromServices(svc, appbuild.FlowEdits(svc))
	if err != nil {
		t.Fatal(err)
	}
	app, err := httpapi.NewApp(
		svc.FS(), svc.Paths(), svc.ProjectFiles(), svc.Templater(), svc.Meta(), svc.Store(), svc.Versions(),
		svc.EntityManager(), svc.Searcher(), svc.VisibleSearcher(), svc.ACL(),
		resolver, svc.Audit(), svc.State(), httpapi.UngatedCommandAuthorizer(), appbuild.CompiledWorlds(svc),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := Services(app, svc); err != nil {
		t.Fatal(err)
	}
	app.SetPrincipalResolver(func(*http.Request) principal.Principal {
		return principal.Principal{User: user, Tool: principal.ToolDataEntry}
	})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	app.NewRouter().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// TestRelationRules_WebCreateJudgesTemplateDefaults pins TKT-95XCNUY: a web
// API create judges the new source with its template defaults and computed
// values, for relations in the body, in a batch and in a rows property, and
// refuses before anything is written. A value the caller sends still decides.
func TestRelationRules_WebCreateJudgesTemplateDefaults(t *testing.T) {
	guards := `"relations":{"guards":{"data":[{"type":"ticket","id":"T-1"}]}}`
	for _, tc := range []struct {
		name, path, body string
		allowed          bool
	}{
		{"relations in the body", "/api/v1/policies", `{"id":"P-1","face":"draft",` + guards + `}`, false},
		{"a computed value", "/api/v1/policies",
			`{"id":"P-1","face":"draft","relations":{"warns":{"data":[{"type":"ticket","id":"T-1"}]}}}`, false},
		{"a batch", "/api/v1/_batch", `{"entities":[{"ref":"p","type":"policy","id":"P-1","face":"draft"}],` +
			`"relations":[{"from":{"ref":"p"},"type":"guards","to":{"id":"T-1"}}]}`, false},
		{"a rows reference", "/api/v1/policies",
			`{"id":"P-1","face":"draft","properties":{"lines":[{"item":"T-1"}]}}`, false},
		{"a batch with the caller's value", "/api/v1/_batch", `{"entities":[{"ref":"p","type":"policy",` +
			`"id":"P-1","face":"draft","properties":{"title":"open"}}],` +
			`"relations":[{"from":{"ref":"p"},"type":"guards","to":{"id":"T-1"}}]}`, true},
		{"a rows reference with the caller's value", "/api/v1/policies",
			`{"id":"P-1","face":"draft","properties":{"title":"open","lines":[{"item":"T-1"}]}}`, true},
		{"the caller's value", "/api/v1/policies",
			`{"id":"P-1","face":"draft","properties":{"title":"open"},` + guards + `}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := relationRulesServices(t)
			dir := filepath.Join(svc.Paths().Root, "templates", "entities")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "policy.md"), []byte("---\ntitle: shut\n---\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			seedRow(t, svc, "ticket", "T-1", "", "target")
			code, body := webPost(t, svc, "bob", tc.path, tc.body)
			if code == http.StatusNotImplemented {
				t.Skip("this backend has no atomic batch; the postgres job runs it")
			}
			n, err := svc.Store().CountEntities(context.Background(), store.EntityQuery{
				Type: "policy", Faces: store.AllFaces(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.allowed {
				if code >= http.StatusBadRequest || n != 1 {
					t.Errorf("POST = %d, %d policies: %s", code, n, body)
				}
				return
			}
			if code != http.StatusForbidden || n != 0 {
				t.Errorf("POST = %d, %d policies stored, want 403 and none: %s", code, n, body)
			}
		})
	}
}
