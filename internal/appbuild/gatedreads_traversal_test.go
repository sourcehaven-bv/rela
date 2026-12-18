package appbuild_test

import (
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

const traversalMetamodel = `version: "1.0"
entities:
  ticket:
    label: Ticket
    plural: tickets
    id_prefix: "T-"
    id_type: sequential
    properties:
      status:
        type: string
  person:
    label: Person
    plural: people
    id_prefix: "P-"
    id_type: sequential
    properties:
      name:
        type: string
relations:
  owned-by:
    from: [ticket]
    to: [person]
validations:
  - name: done-needs-owner
    entity_type: ticket
    when_condition: "entity.status == 'done'"
    then_condition: "related(entity, 'owned-by')"
    severity: error
`

// bob reads tickets but not people, so to him an owner does not exist.
const traversalPolicy = `roles:
  viewer:
    read: [ticket]
assignments:
  bob: viewer
`

// The MCP validator answers related() through the caller's gate: a hidden
// target is a nonexistent one, the same as on a read.
func TestGatedReads_ValidatorTraversalUsesCallerGate(t *testing.T) {
	root := t.TempDir()
	writeMetamodelBody(t, root, traversalMetamodel)
	writePolicy(t, root, traversalPolicy)
	svc, err := appbuildOnDisk(t, root)
	if err != nil {
		t.Fatalf("appbuild.New: %v", err)
	}
	defer svc.Close()
	for _, id := range []string{"T-1", "T-2"} {
		seedEntity(t, svc, id, "ticket", map[string]any{"status": "done"})
	}
	seedEntity(t, svc, "P-1", "person", map[string]any{"name": "p"})
	seedRelation(t, svc, "T-1", "owned-by", "P-1")
	rule := metamodel.ValidationRule{
		Name: "done-needs-owner", EntityType: "ticket",
		WhenCondition: "entity.status == 'done'", ThenCondition: "related(entity, 'owned-by')",
		Severity: "error",
	}

	raw, err := svc.Validator().CheckRule(bobCtx(t, svc, principal.ToolCLI), rule)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(raw, []string{"T-2"}) {
		t.Fatalf("system validator violations = %v, want [T-2]", raw)
	}

	gated, err := svc.GatedReads().Validator.CheckRule(bobCtx(t, svc, principal.ToolMCP), rule)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(gated)
	if !slices.Equal(gated, []string{"T-1", "T-2"}) {
		t.Fatalf("gated violations = %v, want [T-1 T-2]: bob cannot see P-1", gated)
	}
}
