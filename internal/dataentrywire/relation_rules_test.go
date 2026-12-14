//go:build !postgres

package dataentrywire

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/storage"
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
relations:
  blocks: {label: blocks, from: [ticket], to: [ticket]}
  relates: {label: relates, from: [ticket], to: [ticket]}
  covers: {label: covers, from: [policy], to: [ticket]}
`

// Nobody may add or remove blocks. covers may be added only from a policy
// titled "open". alice reads the draft face of a policy, bob every face.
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
		"data-entry.yaml": "app:\n  name: Test\n",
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
	svc, err := appbuild.New(appbuild.Config{FS: fs, Paths: paths, ScriptEngine: script.NewEngine(), Audit: sink})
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
	if err := svc.Store().CreateEntity(context.Background(), e); err != nil {
		t.Fatalf("seed %s: %v", id, err)
	}
}

func deniedRules(sink *audit.Memory) []audit.Record {
	var out []audit.Record
	for _, r := range sink.Records() {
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
		denied := deniedRules(sink)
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

// TestRelationRules_ManagerAgreesWithWeb pins that the field-gated manager
// and the data-entry API give the same answer for an edge of a whole faced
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
			_, err := gated.CreateRelation(ctx, key, entity.RelationOptions{})
			if tc.allowed != (err == nil) {
				t.Errorf("manager: err = %v, want allowed = %v", err, tc.allowed)
			}
			if err != nil && !strings.Contains(err.Error(), "relation-affordance:not-creatable:covers") {
				t.Errorf("manager refused for another reason: %v", err)
			}
			if err == nil {
				if err := svc.Store().DeleteRelation(context.Background(), key); err != nil {
					t.Fatal(err)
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

func webCreateRelation(
	t *testing.T, svc *appbuild.Services, user string, key entity.RelationKey,
) (code int, body string) {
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
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/api/v1/policies/"+key.From+"/relations/"+key.Type, strings.NewReader(`{"id":"`+key.To+`"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	app.NewRouter().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}
