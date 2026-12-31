package entitymanager_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// relationWritesManagerPolicy lets an agent create decisions only, while its
// user may link a requirement to a decision through a relation grant.
const relationWritesManagerPolicy = `
roles:
  analyst:
    read: [requirement, decision]
    create: [decision]
    update: [decision]
    permissions: [link-decisions]
assignments:
  alice: analyst
client_baselines:
  agents:
    applies_to: [agent]
    create: [decision]
    update: [decision]
    delete: [decision]
    relation_writes: [informed-by]
relation_grants:
  informed-by:
    permission: link-decisions
  supersedes:
    permission: link-decisions
`

func relationWritesManager(t *testing.T) *entitymanager.Manager {
	t.Helper()
	policy, err := acl.LoadPolicyBytes([]byte(relationWritesManagerPolicy))
	if err != nil {
		t.Fatalf("LoadPolicyBytes: %v", err)
	}
	st := memstore.New()
	decl, err := acl.NewDeclarative(policy, aclstore.MustNewGraph(st), st)
	if err != nil {
		t.Fatalf("NewDeclarative: %v", err)
	}
	for id, typ := range map[string]string{"REQ-001": "requirement", "DEC-001": "decision"} {
		e := entity.New(id, typ)
		e.SetString("title", id)
		if cErr := st.CreateEntity(context.Background(), e); cErr != nil {
			t.Fatalf("seed %s: %v", id, cErr)
		}
	}
	mgr, err := entitymanager.New(entitymanager.Deps{
		Store:       st,
		Meta:        parseMeta(t),
		Templater:   nopTemplater{},
		Audit:       audit.Nop{},
		ACL:         decl,
		Transitions: transitions.NoTransitions(),
		FieldGate:   entitymanager.AllowAllFieldGate{},
		Copies: entitymanager.CopyDeps{
			ReadGate:   entitymanager.AllowAllCopyReadGate{},
			Visibility: allowAllCopyVisibility(t, st),
		},
		AnchorGuard: entitymanager.NopAnchorGuard{},
	})
	if err != nil {
		t.Fatalf("entitymanager.New: %v", err)
	}
	return mgr
}

func TestCeilingRelationWrites_AgentLinksWithoutSourceCreate(t *testing.T) {
	t.Parallel()
	mgr := relationWritesManager(t)
	ctx := entitymanager.BindAs(ctxAsClient("agent", nil), t, mgr)

	key := entity.RelationKey{From: "REQ-001", Type: "informed-by", To: "DEC-001"}
	if _, err := mgr.CreateRelation(ctx, key, entity.RelationOptions{}); err != nil {
		t.Fatalf("listed edge refused: %v", err)
	}
	content := "linked by the agent"
	if _, err := mgr.UpdateRelation(ctx, key, entity.RelationOptions{Content: &content}); err != nil {
		t.Fatalf("listed edge update refused: %v", err)
	}
	if err := mgr.DeleteRelation(ctx, key); err != nil {
		t.Fatalf("listed edge delete refused: %v", err)
	}

	unlisted := entity.RelationKey{From: "REQ-001", Type: "supersedes", To: "DEC-001"}
	_, err := mgr.CreateRelation(ctx, unlisted, entity.RelationOptions{})
	assertCeilingDenied(t, err, "unlisted edge")

	_, err = mgr.CreateEntity(ctx, entity.New("", "requirement"), entity.CreateOptions{})
	assertCeilingDenied(t, err, "source entity create")
}

func assertCeilingDenied(t *testing.T, err error, what string) {
	t.Helper()
	var fe *acl.ForbiddenError
	if !errors.As(err, &fe) {
		t.Fatalf("%s: error = %v, want *acl.ForbiddenError", what, err)
	}
	if fe.Decision.RuleKind != "client-ceiling" {
		t.Errorf("%s: denied by %q, want client-ceiling (%s)", what, fe.Decision.RuleKind, fe.Decision.Reason)
	}
}
