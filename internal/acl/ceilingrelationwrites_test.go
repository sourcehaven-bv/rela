package acl

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// relationWritesPolicy models an agent that may create and edit tasks only,
// acting for a planner who may assign people to tasks through a relation grant.
const relationWritesPolicy = `
roles:
  planner:
    read: ["*"]
    create: [task]
    update: [task]
    permissions: [assign-work, unassign-work]
  admin:
    read: ["*"]
    create: ["*"]
    update: ["*"]
    delete: ["*"]
  admin-assigner:
    read: ["*"]
    create: ["*"]
    update: ["*"]
    delete: ["*"]
    permissions: [assign-work]
assignments:
  alice: planner
  root: admin
  boss: admin-assigner
client_baselines:
  agent:
    applies_to: [agent]
    create: [task]
    update: [task]
    delete: [task]
    relation_writes: [responsible_for]
  strict-agent:
    applies_to: [strict-agent]
    create: [task]
    update: [task]
    delete: [task]
    deny_permissions: [unassign-work]
    relation_writes: [responsible_for]
  deny-agent:
    applies_to: [deny-agent]
    deny_write: [person]
    relation_writes: [responsible_for]
  plain-agent:
    applies_to: [plain-agent]
    create: [task]
    update: [task]
    delete: [task]
scope_grants:
  assign:
    relation_writes: [responsible_for]
relation_grants:
  responsible_for:
    create: assign-work
    update: assign-work
    delete: unassign-work
  reports_to:
    permission: assign-work
`

func relationWritesRequest(t *testing.T, user, principalType string, scopes ...string) *Request {
	t.Helper()
	d := mustDeclarative(t, relationWritesPolicy)
	p := principal.VerifiedFrom(user, principal.ToolMCP, principal.Claims{
		PrincipalType: principalType, Scopes: scopes,
	})
	r, err := d.ForIdentity(identityFor(t.Context(), t, d, p))
	if err != nil {
		t.Fatalf("ForIdentity(%q, %q): %v", user, principalType, err)
	}
	return r
}

func assignEdge(relType string, face entity.Face) RelationSubject {
	return RelationSubject{Type: relType, FromType: "person", FromID: "PER-1", FromFace: face}
}

func TestCeilingRelationWrites_Relations(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		user, ptype   string
		scopes        []string
		op            Op
		subject       RelationSubject
		allow         bool
		denyRuleKind  string
		reasonMention string
	}{
		{name: "listed edge with the grant", user: "alice", ptype: "agent", op: OpCreate,
			subject: assignEdge("responsible_for", ""), allow: true},
		{name: "listed edge update", user: "alice", ptype: "agent", op: OpUpdate,
			subject: assignEdge("responsible_for", ""), allow: true},
		{name: "listed edge delete", user: "alice", ptype: "agent", op: OpDelete,
			subject: assignEdge("responsible_for", ""), allow: true},
		{name: "unlisted edge with the grant", user: "alice", ptype: "agent", op: OpCreate,
			subject: assignEdge("reports_to", ""), denyRuleKind: "client-ceiling"},
		{name: "permission axis leaves the other verbs", user: "alice", ptype: "strict-agent", op: OpCreate,
			subject: assignEdge("responsible_for", ""), allow: true},
		{name: "wildcard user without the grant", user: "root", ptype: "deny-agent", op: OpCreate,
			subject: assignEdge("responsible_for", ""), denyRuleKind: "client-ceiling",
			reasonMention: "lists \"responsible_for\" under relation_writes"},
		{name: "wildcard user with the grant", user: "boss", ptype: "deny-agent", op: OpCreate,
			subject: assignEdge("responsible_for", ""), allow: true},
		{name: "tail on a face the ceiling closes", user: "boss", ptype: "deny-agent", op: OpCreate,
			subject: assignEdge("responsible_for", "draft"), denyRuleKind: "client-ceiling",
			reasonMention: "face \"draft\""},
		{name: "identity edge from a faced source", user: "boss", ptype: "deny-agent", op: OpCreate,
			subject: RelationSubject{Type: "responsible_for", FromType: "person", FromID: "PER-1",
				FamilyFaces: []entity.Face{"draft", "published"}}, allow: true},
		{name: "unresolved source type", user: "alice", ptype: "agent", op: OpCreate,
			subject: RelationSubject{Type: "responsible_for", FromID: "PER-1"}, denyRuleKind: "client-ceiling",
			reasonMention: "does not permit create on \"\""},
		{name: "ceiling withholds the permission", user: "alice", ptype: "strict-agent", op: OpDelete,
			subject: assignEdge("responsible_for", ""), denyRuleKind: "client-ceiling",
			reasonMention: "withholds permission \"unassign-work\""},
		{name: "baseline without the key", user: "alice", ptype: "plain-agent", op: OpCreate,
			subject: assignEdge("responsible_for", ""), denyRuleKind: "client-ceiling"},
		{name: "scope grant opens the edge", user: "alice", ptype: "plain-agent", scopes: []string{"assign"},
			op: OpCreate, subject: assignEdge("responsible_for", ""), allow: true},
		{name: "unknown scope opens nothing", user: "alice", ptype: "plain-agent", scopes: []string{"other"},
			op: OpCreate, subject: assignEdge("responsible_for", ""), denyRuleKind: "client-ceiling"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := relationWritesRequest(t, tc.user, tc.ptype, tc.scopes...)
			got := r.AuthorizeWrite(t.Context(), WriteRequest{Op: tc.op, Subject: tc.subject})
			if got.Allow != tc.allow {
				t.Fatalf("allow = %v, want %v (%s)", got.Allow, tc.allow, got.Reason)
			}
			if tc.allow && got.RuleKind != "relation-grant" {
				t.Errorf("allowed by %q, want relation-grant", got.RuleKind)
			}
			if tc.denyRuleKind != "" && got.RuleKind != tc.denyRuleKind {
				t.Errorf("denied by %q, want %q (%s)", got.RuleKind, tc.denyRuleKind, got.Reason)
			}
			if tc.reasonMention != "" && !strings.Contains(got.Reason, tc.reasonMention) {
				t.Errorf("reason %q does not mention %q", got.Reason, tc.reasonMention)
			}
		})
	}
}

func TestCeilingRelationWrites_EntityWritesStayClosed(t *testing.T) {
	t.Parallel()
	for _, ptype := range []string{"agent", "deny-agent"} {
		for _, user := range []string{"alice", "boss"} {
			r := relationWritesRequest(t, user, ptype)
			for _, op := range []Op{OpCreate, OpUpdate, OpDelete} {
				got := r.AuthorizeWrite(t.Context(), WriteRequest{
					Op: op, Subject: NewFacelessEntitySubject("person", entityIDFor(op)),
				})
				if got.Allow {
					t.Errorf("%s as %s: %s on person allowed; relation_writes must not open entity writes",
						user, ptype, op)
				}
			}
		}
	}
}

func entityIDFor(op Op) string {
	if op == OpCreate {
		return ""
	}
	return "PER-1"
}

func TestCeilingRelationWrites_InactiveCeilingOpensNothing(t *testing.T) {
	t.Parallel()
	p := mustPolicy(t, relationWritesPolicy)
	if p.ceilingFor("user", []string{"assign"}).permitsRelationWrite("responsible_for") {
		t.Error("a principal with no baseline got a relation_writes opening from a scope")
	}
	if !p.ceilingFor("plain-agent", []string{"assign"}).permitsRelationWrite("responsible_for") {
		t.Error("the scope grant did not add its relation type")
	}
	if p.ceilingFor("plain-agent", nil).permitsRelationWrite("responsible_for") {
		t.Error("a baseline without relation_writes opened the relation type")
	}
}

func TestCeilingRelationWrites_LoadErrors(t *testing.T) {
	t.Parallel()
	const head = `
roles:
  planner:
    read: ["*"]
    permissions: [assign-work]
role_relations:
  owner_of:
    confers: owner
    requires_permission: delegate-owner
  steward_of:
    confers: steward
inherit_roles_through: [part_of]
relation_grants:
  responsible_for:
    permission: assign-work
  steward_of:
    permission: assign-work
`
	tests := []struct {
		name, block, want string
	}{
		{"no relation grant", "client_baselines:\n  agent:\n    applies_to: [agent]\n" +
			"    relation_writes: [reports_to]\n", "has no relation_grants entry"},
		{"gated role relation", "client_baselines:\n  agent:\n    applies_to: [agent]\n" +
			"    relation_writes: [owner_of]\n", "confers a role"},
		{"ungated role relation with a relation grant", "client_baselines:\n  agent:\n" +
			"    applies_to: [agent]\n    relation_writes: [steward_of]\n", "confers a role"},
		{"membership relation", "client_baselines:\n  agent:\n    applies_to: [agent]\n" +
			"    relation_writes: [member-of]\n", "confers a role"},
		{"inherited roles relation", "client_baselines:\n  agent:\n    applies_to: [agent]\n" +
			"    relation_writes: [part_of]\n", "confers a role"},
		{"role relation in a scope grant", "scope_grants:\n  assign:\n" +
			"    relation_writes: [steward_of]\n", "confers a role"},
		{"wildcard", "client_baselines:\n  agent:\n    applies_to: [agent]\n" +
			"    relation_writes: [\"*\"]\n", "no wildcard"},
		{"face", "client_baselines:\n  agent:\n    applies_to: [agent]\n" +
			"    relation_writes: [responsible_for@draft]\n", "no face"},
		{"blank", "client_baselines:\n  agent:\n    applies_to: [agent]\n" +
			"    relation_writes: [\" \"]\n", "must not be empty"},
		{"scope grant without relation grant", "scope_grants:\n  assign:\n" +
			"    relation_writes: [reports_to]\n", "scope_grants.assign.relation_writes"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := LoadPolicyBytes([]byte(head + tc.block))
			if err == nil {
				t.Fatal("policy loaded; want an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestCeilingRelationWrites_PaddedEntryMatches(t *testing.T) {
	t.Parallel()
	p := mustPolicy(t, strings.Replace(relationWritesPolicy,
		"relation_writes: [responsible_for]\n  strict-agent", "relation_writes: [\" responsible_for \"]\n  strict-agent", 1))
	if !p.ceilingFor("agent", nil).permitsRelationWrite("responsible_for") {
		t.Error("a padded relation_writes entry did not match after normalization")
	}
}
