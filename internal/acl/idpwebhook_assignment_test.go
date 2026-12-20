package acl_test

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// An assignment of the IdP webhook's old, unreserved name moves to its
// reserved name, so a request asserting the old name gets no role
// (BUG-S6S1Z0).
func TestValidate_MovesLegacyIDPWebhookAssignment(t *testing.T) {
	p, err := acl.LoadPolicyBytes([]byte(`
roles:
  syncer: {read: ["*"]}
assignments:
  "webhook:user.created": syncer
  alice: syncer
`))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.Assignments["webhook:user.created"]; ok {
		t.Error("the legacy name still holds a role")
	}
	if got := p.Assignments[principal.IDPWebhookPrefix+"user.created"]; got != "syncer" {
		t.Errorf("reserved name holds %q, want syncer", got)
	}
	if p.Assignments["alice"] != "syncer" {
		t.Error("an unrelated assignment changed")
	}
}

func TestValidate_LegacyAndReservedIDPWebhookAssignmentsMustAgree(t *testing.T) {
	_, err := acl.LoadPolicyBytes([]byte(`
roles:
  a: {read: ["*"]}
  b: {read: ["*"]}
assignments:
  "webhook:user.created": a
  "system:idp-webhook:user.created": b
`))
	if err == nil || !strings.Contains(err.Error(), "identity provider webhook") {
		t.Fatalf("err = %v, want a conflict error", err)
	}
	p, err := acl.LoadPolicyBytes([]byte(`
roles:
  a: {read: ["*"]}
assignments:
  "webhook:user.created": a
  "system:idp-webhook:user.created": a
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Assignments) != 1 {
		t.Errorf("assignments = %v, want only the reserved name", p.Assignments)
	}
}
