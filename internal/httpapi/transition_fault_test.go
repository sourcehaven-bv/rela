package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
)

// faultBinder fails every `related(...)` bind with [pqFault].
type faultBinder struct{}

func (faultBinder) Bind(
	context.Context, string, []string, ...*predicate.Program,
) (func(string) predicate.TraversalFunc, error) {
	return nil, errors.New(pqFault)
}

// faultLookup fails every edge count with [pqFault].
type faultLookup struct{}

func (faultLookup) OutgoingCounts(context.Context, entity.Ref) (map[string]int, error) {
	return nil, errors.New(pqFault)
}

// TestTransitionWhenFault_NoBackendText pins that a `when:` whose store read
// fails is refused without the store's text: the refusal is a 422, so its
// detail reaches the client (BUG-E3V44J).
func TestTransitionWhenFault_NoBackendText(t *testing.T) {
	status := metamodel.PropertyDef{Type: "work-status"}
	meta := &metamodel.Metamodel{
		Types: map[string]metamodel.CustomType{"work-status": {
			Values: []string{"open", "done", "parked"}, Initial: "open",
			Transitions: []metamodel.TransitionDef{
				{From: "open", To: "done", When: "related(entity, 'owned-by')"},
				{From: "open", To: "parked", When: "has_relation(entity, 'owned-by')"},
			},
		}},
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Properties: map[string]metamodel.PropertyDef{"status": status}},
			"person": {},
		},
		Relations: map[string]metamodel.RelationDef{"owned-by": {From: []string{"ticket"}, To: []string{"person"}}},
	}
	set, err := transitions.CompileTransitions(meta, transitions.WithTransitionTraversals(faultBinder{}))
	if err != nil {
		t.Fatal(err)
	}
	ticket := func(s string) *entity.Entity {
		e := entity.New("TKT-1", "ticket")
		e.SetString("status", s)
		return e
	}
	for _, to := range []string{"done", "parked"} {
		t.Run(to, func(t *testing.T) {
			err := set.EnforceUpdate(context.Background(), ticket("open"), ticket(to), nil, faultLookup{})
			if !errors.Is(err, transitions.ErrPreconditionFailed) {
				t.Fatalf("err = %v, want a precondition refusal", err)
			}
			rec := httptest.NewRecorder()
			writeWriteRefused(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/tickets/TKT-1", http.NoBody), err)
			if body := rec.Body.String(); strings.Contains(body, "tenant_42") || strings.Contains(body, "SQLSTATE") {
				t.Errorf("status %d leaks the fault: %s", rec.Code, body)
			}
		})
	}
}
