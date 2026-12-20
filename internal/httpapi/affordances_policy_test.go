package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/relresolve"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"

	"gopkg.in/yaml.v3"
)

// buildPolicyApp wires a real affordances.Resolver (compiled from the
// given acl.yaml source) behind the httpapi policyResolver, sharing
// the App's store as the relation lookup. This exercises the full
// production chain end-to-end: acl.yaml → affordances.New →
// policyResolver → wire shape / 403 / audit.
//
//nolint:unparam,nolintlint // extra is passed only by the sqlite-tagged as-of tests, so unparam fires under default tags only
func buildPolicyApp(t *testing.T, aclYAML string, sink audit.Audit, extra ...appbuildtest.Option) *App {
	t.Helper()
	app := buildAppWithACLAndAudit(t, acl.NopACL{}, sink, extra...)

	var policy acl.Policy
	if err := yaml.Unmarshal([]byte(aclYAML), &policy); err != nil {
		t.Fatalf("unmarshal acl.yaml: %v", err)
	}
	declarative, err := acl.NewDeclarative(&policy, aclstore.MustNewGraph(app.store), app.store)
	if err != nil {
		t.Fatalf("acl.NewDeclarative: %v", err)
	}
	// The traversal binder production wires (ResolverFromProfile), so a
	// `related(...)` grant compiles here as it does there.
	traversals, err := relresolve.NewStoreBinder(app.Meta(), relresolve.Ungated, app.store)
	if err != nil {
		t.Fatalf("relresolve.NewStoreBinder: %v", err)
	}
	resolver, err := affordances.New(app.Meta(),
		storeRelationLookup{st: app.store}, declarative, affordances.WithTraversals(traversals))
	if err != nil {
		t.Fatalf("affordances.New: %v", err)
	}
	setTestResolver(t, app, &policyResolver{inner: resolver})
	// Also install the policy as the app's ACL. buildAppWithACLAndAudit seeds
	// NopACL, but a test that hands this helper a policy is modeling a
	// CONFIGURED deployment, and code that switches on the ACL implementation
	// (revealIsPrivileged, permitsGatedUIElement) would otherwise see "no
	// policy" while the field resolver enforced one.
	setTestACL(t, app, declarative)
	return app
}

//nolint:unparam // user is explicit per test, as for getAs: it documents the principal each case exercises
func patchAs(t *testing.T, app *App, user, id, body string) (status int, respBody string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/tickets/"+id, strings.NewReader(body))
	req = req.WithContext(acltest.Bind(principal.With(req.Context(),
		principal.Principal{User: user, Tool: principal.ToolDataEntry}), t, app.acl))
	rec := httptest.NewRecorder()
	app.write.handleV1UpdateEntity(rec, req, "ticket", "tickets", id)
	return rec.Code, rec.Body.String()
}

//nolint:unparam // user is intentionally explicit per-test (documents the principal each case exercises)
func getAs(t *testing.T, app *App, user, id string) v1.Entity {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tickets/"+id, http.NoBody)
	req = req.WithContext(acltest.Bind(principal.With(req.Context(),
		principal.Principal{User: user, Tool: principal.ToolDataEntry}), t, app.acl))
	rec := httptest.NewRecorder()
	app.entities.handleV1GetEntity(rec, req, "ticket", "tickets", id)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: got %d, want 200; body=%s", id, rec.Code, rec.Body.String())
	}
	var e v1.Entity
	if err := json.NewDecoder(rec.Body).Decode(&e); err != nil {
		t.Fatalf("decode GET: %v", err)
	}
	return e
}

// AC3 end-to-end: a field grant whose predicate evaluates false yields
// _fields.status.writable=false on GET AND a 403 on the PATCH, with
// the TKT-G7N5 wire rule_id (DR-C5 — not a new rule_kind). The role may
// update tickets: a role that may not is refused by the row-level check
// before any field verdict, like the manager does.
func TestPolicyResolver_FieldPredicate_WireAndWrite(t *testing.T) {
	const aclYAML = `
roles:
  triager:
    update: [ticket]
    fields:
      ticket:
        - field: status
          when: "entity.title == 'editable'"
assignments:
  alice: triager
`
	app := buildPolicyApp(t, aclYAML, nil)
	seedEntity(app, &entity.Entity{
		ID:         "TKT-001",
		Type:       "ticket",
		Properties: map[string]any{"title": "locked", "status": "open"},
	})

	// GET: status is denied (title != "editable") → writable=false.
	got := getAs(t, app, "alice", "TKT-001")
	if got.FieldAffordances == nil {
		t.Fatal("FieldAffordances nil")
	}
	fa := *got.FieldAffordances
	if w := fa["status"].Writable; w == nil || *w {
		t.Errorf("status.writable: got %v, want *false", w)
	}

	// PATCH status → 403 with the TKT-G7N5 wire rule_id.
	code, body := patchAs(t, app, "alice", "TKT-001", `{"properties":{"status":"closed"}}`)
	if code != http.StatusForbidden {
		t.Fatalf("PATCH: got %d, want 403; body=%s", code, body)
	}
	if !strings.Contains(body, `"field-affordance:read-only:status"`) {
		t.Errorf("body must carry the TKT-G7N5 rule_id, got: %s", body)
	}
	// The external body must NOT leak the role/predicate attribution.
	if strings.Contains(body, "role=triager") || strings.Contains(body, "attribution") {
		t.Errorf("wire body leaked attribution: %s", body)
	}
}

// DR-C5 two-channel: the audit Summary carries the role attribution the
// wire body withholds.
func TestPolicyResolver_AuditCarriesAttribution(t *testing.T) {
	const aclYAML = `
roles:
  triager:
    update: [ticket]
    fields:
      ticket:
        - field: status
          when: "entity.title == 'editable'"
assignments:
  alice: triager
`
	sink := audit.NewMemory()
	app := buildPolicyApp(t, aclYAML, sink)
	seedEntity(app, &entity.Entity{
		ID:         "TKT-001",
		Type:       "ticket",
		Properties: map[string]any{"title": "locked", "status": "open"},
	})

	// PATCH directly, with NO prior GET — attribution rides on the
	// write-path verdict, not a GET-populated side table (RR-1DRR).
	code, _ := patchAs(t, app, "alice", "TKT-001", `{"properties":{"status":"closed"}}`)
	if code != http.StatusForbidden {
		t.Fatalf("PATCH: got %d, want 403", code)
	}
	records := sink.Records()
	if len(records) != 1 {
		t.Fatalf("audit records: got %d, want 1", len(records))
	}
	sum := records[0].Summary
	if !strings.Contains(sum, "rule_id=field-affordance:read-only:status") {
		t.Errorf("audit summary missing wire rule_id: %q", sum)
	}
	if !strings.Contains(sum, "attribution=") || !strings.Contains(sum, "role=triager") {
		t.Errorf("audit summary missing role attribution: %q", sum)
	}
}

// AC5 end-to-end: a relation grant with create:false yields
// _relations.depends_on.creatable=false AND a 403 on the actual
// relation-create POST (S5: drive the write, not just the wire shape).
func TestPolicyResolver_RelationCreate_WireAndWrite(t *testing.T) {
	const aclYAML = `
roles:
  triager:
    create: [ticket]
    delete: [ticket]
    relations:
      ticket:
        - relation: depends_on
          create: false
          remove: true
assignments:
  alice: triager
`
	app := buildPolicyApp(t, aclYAML, nil)
	seedEntity(app, &entity.Entity{
		ID:         "TKT-001",
		Type:       "ticket",
		Properties: map[string]any{"title": "x", "status": "open"},
	})
	seedEntity(app, &entity.Entity{
		ID:         "TKT-002",
		Type:       "ticket",
		Properties: map[string]any{"title": "y", "status": "open"},
	})

	// Wire shape: creatable=false (sparse).
	got := getAs(t, app, "alice", "TKT-001")
	if got.RelationAffordances == nil {
		t.Fatal("RelationAffordances nil")
	}
	dep, ok := (*got.RelationAffordances)["depends_on"]
	if !ok {
		t.Fatalf("depends_on affordance missing; got %+v", *got.RelationAffordances)
	}
	if dep.Creatable == nil || *dep.Creatable {
		t.Errorf("depends_on.creatable: got %v, want *false", dep.Creatable)
	}
	if dep.Removable != nil && !*dep.Removable {
		t.Errorf("depends_on.removable: got *false, want allowed (nil or *true)")
	}

	// Write: POST .../relations/depends_on → 403 with the create rule_id.
	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/tickets/TKT-001/relations/depends_on",
		strings.NewReader(`{"id":"TKT-002"}`))
	req = req.WithContext(principal.With(req.Context(),
		principal.Principal{User: "alice", Tool: principal.ToolDataEntry}))
	rec := httptest.NewRecorder()
	app.write.handleV1CreateRelation(rec, req, "ticket", "TKT-001", "depends_on")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("create POST: got %d, want 403; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "relation-affordance:not-creatable:depends_on") {
		t.Errorf("body must carry the not-creatable rule_id, got: %s", rec.Body.String())
	}
}

// AC2 end-to-end: a policy with no affordance blocks produces no
// _fields / _relations deviations — byte-identical to the Nop resolver.
func TestPolicyResolver_NoAffordanceBlocks_PermissiveWire(t *testing.T) {
	// HasAffordanceGrants is false here, so ResolverFromProfile would
	// pick Nop. We assert the resolver path directly: a write-only
	// policy run through affordances.New yields empty verdicts.
	const aclYAML = `
roles:
  admin: { create: ["*"], update: ["*"], delete: ["*"] }
assignments:
  alice: admin
`
	app := buildPolicyApp(t, aclYAML, nil)
	seedEntity(app, &entity.Entity{
		ID:         "TKT-001",
		Type:       "ticket",
		Properties: map[string]any{"title": "x", "status": "open"},
	})

	got := getAs(t, app, "alice", "TKT-001")
	if got.FieldAffordances != nil && len(*got.FieldAffordances) != 0 {
		t.Errorf("expected no field affordances, got %+v", *got.FieldAffordances)
	}
	if got.RelationAffordances != nil && len(*got.RelationAffordances) != 0 {
		t.Errorf("expected no relation affordances, got %+v", *got.RelationAffordances)
	}
}

// BUG-826XOX end to end: a restricting relations: block does not take away
// an edge create that another global role allows. everyone holds create on
// ticket and lists no grant for depends_on, so alice may still create one.
// everyone holds no delete, so the triager's remove: false still holds.
func TestPolicyResolver_RelationCreate_UnionLiftsRestriction(t *testing.T) {
	const aclYAML = `
roles:
  everyone:
    read: [ticket]
    create: [ticket]
  triager:
    read: [ticket]
    update: [ticket]
    delete: [ticket]
    relations:
      ticket:
        - relation: depends_on
          create: false
          remove: false
assignments:
  alice: triager
`
	app := buildPolicyApp(t, aclYAML, nil)
	for _, id := range []string{"TKT-001", "TKT-002"} {
		seedEntity(app, &entity.Entity{
			ID: id, Type: "ticket", Properties: map[string]any{"title": id, "status": "open"},
		})
	}

	got := getAs(t, app, "alice", "TKT-001")
	if got.RelationAffordances == nil {
		t.Fatal("RelationAffordances nil")
	}
	dep := (*got.RelationAffordances)["depends_on"]
	if dep.Creatable != nil && !*dep.Creatable {
		t.Errorf("depends_on.creatable: got *false, want allowed (nil or *true)")
	}
	if dep.Removable == nil || *dep.Removable {
		t.Errorf("depends_on.removable: got %v, want *false", dep.Removable)
	}

	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/tickets/TKT-001/relations/depends_on",
		strings.NewReader(`{"id":"TKT-002"}`))
	req = req.WithContext(acltest.Bind(principal.With(req.Context(),
		principal.Principal{User: "alice", Tool: principal.ToolDataEntry}), t, app.acl))
	rec := httptest.NewRecorder()
	app.write.handleV1CreateRelation(rec, req, "ticket", "TKT-001", "depends_on")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create POST: got %d, want 201; body=%s", rec.Code, rec.Body.String())
	}

	del := httptest.NewRequest(http.MethodDelete, "/api/v1/tickets/TKT-001/relations/depends_on/TKT-002", http.NoBody)
	del = del.WithContext(acltest.Bind(principal.With(del.Context(),
		principal.Principal{User: "alice", Tool: principal.ToolDataEntry}), t, app.acl))
	rec = httptest.NewRecorder()
	app.write.handleV1DeleteRelation(rec, del, "ticket", "TKT-001", "depends_on", "TKT-002")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("DELETE: got %d, want 403; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "relation-affordance:not-removable:depends_on") {
		t.Errorf("body must carry the not-removable rule_id, got: %s", rec.Body.String())
	}
}
