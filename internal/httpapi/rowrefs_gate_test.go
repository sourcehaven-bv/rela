package dataentry

import (
	"context"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// TestRowRefEdgeGate_FollowsRelationAffordances pins that the gate attached
// to data-entry writes answers like a hand-made relation PATCH (TKT-9KSM2MR).
func TestRowRefEdgeGate_FollowsRelationAffordances(t *testing.T) {
	app := seedTicketWithRelationVerdicts(t, RelationVerdicts{
		Types: map[string]RelationVerdict{"implements": {Creatable: false, Removable: false}},
	})
	gate := copyEdgeGate{affordances: func() affordanceService { return app.affordances }, visible: app.visibleReader}
	from := &entity.Entity{ID: "TKT-001", Type: "ticket"}
	if ok, err := gate.RelationCreatable(context.Background(), from, "implements"); err != nil || ok {
		t.Fatalf("creatable = %v, %v; want false", ok, err)
	}
	if ok, err := gate.RelationRemovable(context.Background(), from, "implements"); err != nil || ok {
		t.Fatalf("removable = %v, %v; want false", ok, err)
	}
}
