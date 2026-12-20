package entitymanager_test

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// seedIncomingOrder sets the incoming order of the edge from each recipe in
// recipes to step to its 1-based position.
func seedIncomingOrder(t *testing.T, st store.Store, step string, recipes []string) {
	t.Helper()
	ctx := context.Background()
	for i, r := range recipes {
		key := entity.RelationKey{From: r, Type: "has-step", To: step}
		props := map[string]any{metamodel.OrderPropertyIn: float64(i + 1)}
		if _, err := st.UpdateRelation(ctx, key, store.RelationData{Properties: props}); err != nil {
			t.Fatalf("seed order of %v: %v", key, err)
		}
	}
}

func writeIncomingOrder(mgr *entitymanager.Manager, from, step string, value float64) error {
	_, err := mgr.UpdateRelation(context.Background(), entity.RelationKey{From: from, Type: "has-step", To: step},
		entity.RelationOptions{Properties: map[string]any{metamodel.OrderPropertyIn: value}})
	return err
}

// TestRenumberAfterOrderWrite_AuthorizesSiblingSources pins BUG-T0MFVJG on a
// handle that is not field-gated, the one the data-entry API writes through.
// An explicit incoming order write that collapses a gap renumbers other
// sources' edges, so the caller must be allowed to update each of them, as
// for a move. One denial refuses the write before anything is written. A
// write that leaves every gap open rewrites no other edge and needs no grant.
func TestRenumberAfterOrderWrite_AuthorizesSiblingSources(t *testing.T) {
	t.Parallel()
	collapsed := 2 + entitymanager.OrderCollapseThreshold/2

	tests := []struct {
		name    string
		denyACL bool
		value   float64
		want    func(rs []string) map[string]any
		refused bool
	}{
		{
			name: "collapse refused for a sibling source the caller may not update", denyACL: true,
			value: collapsed, refused: true,
			want: func(rs []string) map[string]any {
				return map[string]any{rs[0]: 1.0, rs[1]: 2.0, rs[2]: 3.0, rs[3]: 4.0}
			},
		},
		{
			name: "collapse renumbers when every source allows", value: collapsed,
			want: func(rs []string) map[string]any {
				return map[string]any{rs[1]: 1.0, rs[0]: 2.0, rs[2]: 3.0, rs[3]: 4.0}
			},
		},
		{
			name: "write without a collapse needs no sibling grant", denyACL: true, value: 2.5,
			want: func(rs []string) map[string]any {
				return map[string]any{rs[0]: 2.5, rs[1]: 2.0, rs[2]: 3.0, rs[3]: 4.0}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, st, step, rs := incomingFixture(t, acl.NopACL{})
			seedIncomingOrder(t, st, step, rs)
			var a acl.ACL = acl.NopACL{}
			if tc.denyACL {
				a = denyUpdateFromACL{from: rs[2]}
			}
			mgr, err := entitymanager.New(entitymanager.Deps{
				Store: st, Meta: orderableMetamodel(t, "incoming"), Templater: nopTemplater{}, Audit: audit.Nop{},
				ACL: a, Transitions: transitions.NoTransitions(), FieldGate: entitymanager.AllowAllFieldGate{},
				AnchorGuard: entitymanager.NopAnchorGuard{},
			})
			if err != nil {
				t.Fatalf("entitymanager.New: %v", err)
			}

			err = writeIncomingOrder(mgr, rs[0], step, tc.value)
			var denied *acl.ForbiddenError
			switch {
			case tc.refused && !errors.As(err, &denied):
				t.Fatalf("err = %v, want an ACL denial", err)
			case !tc.refused && err != nil:
				t.Fatalf("write: %v", err)
			}
			if got, want := snapshotIncoming(t, st, step), tc.want(rs); !maps.Equal(got, want) {
				t.Errorf("order values = %v, want %v", got, want)
			}
		})
	}
}

// TestRenumberAfterOrderWrite_SkipsUnreadableSiblings pins that the renumber
// after an explicit order write treats an edge whose source the caller
// cannot read as absent, as a move does: its value neither decides whether a
// renumber runs nor is rewritten or audited by one.
func TestRenumberAfterOrderWrite_SkipsUnreadableSiblings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		value float64
		want  func(rs []string) map[string]any
	}{
		{
			name: "collapse among readable siblings renumbers them only", value: 2 + entitymanager.OrderCollapseThreshold/2,
			want: func(rs []string) map[string]any {
				return map[string]any{rs[1]: 1.0, rs[0]: 2.0, rs[2]: 3.0, rs[3]: 3.0}
			},
		},
		{
			name: "collapse against the hidden sibling renumbers nothing", value: 3 + entitymanager.OrderCollapseThreshold/2,
			want: func(rs []string) map[string]any {
				return map[string]any{rs[0]: 3 + entitymanager.OrderCollapseThreshold/2, rs[1]: 2.0, rs[2]: 3.0, rs[3]: 4.0}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, st, step, rs := incomingFixture(t, hideOneACL{})
			seedIncomingOrder(t, st, step, rs)
			hidden := rs[2]
			mem := audit.NewMemory()
			mgr := readGatedOrderManager(t, st, "incoming", hidden, mem)

			if err := writeIncomingOrder(mgr, rs[0], step, tc.value); err != nil {
				t.Fatalf("write: %v", err)
			}
			if got, want := snapshotIncoming(t, st, step), tc.want(rs); !maps.Equal(got, want) {
				t.Errorf("order values = %v, want %v", got, want)
			}
			requireNoAuditOf(t, mem, hidden)
		})
	}
}
