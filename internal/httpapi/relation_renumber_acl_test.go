package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// orderInReadOnlyFor makes the incoming order field of has-step read-only
// on edges from one source, and leaves every other field writable.
type orderInReadOnlyFor struct {
	fakeResolver
	id string
}

func (r orderInReadOnlyFor) RelationVerdicts(_ context.Context, row *entity.Entity) RelationVerdicts {
	verdict := RelationVerdict{Creatable: true, Removable: true}
	if row != nil && row.ID == r.id {
		verdict.Fields = map[string]bool{metamodel.OrderPropertyIn: false}
	}
	return RelationVerdicts{Types: map[string]RelationVerdict{"has-step": verdict}}
}

func (r orderInReadOnlyFor) UnconditionalRelationVerdicts(ctx context.Context, row *entity.Entity) RelationVerdicts {
	return r.RelationVerdicts(ctx, row)
}

// hideSourceACL allows every write and hides one entity from every reader.
type hideSourceACL struct {
	acl.NopACL
	hidden string
}

func (h hideSourceACL) ReadableFacesByType(
	_ context.Context, idsByType map[string][]string,
) (map[string]acl.FaceVerdicts, error) {
	out := make(map[string]acl.FaceVerdicts, len(idsByType))
	for typ, ids := range idsByType {
		byID := map[string]acl.FaceVerdict{}
		for _, id := range ids {
			if id != h.hidden {
				byID[id] = acl.AllFacesVerdict()
			}
		}
		out[typ] = acl.PerEntityVerdicts(byID)
	}
	return out, nil
}

// newIncomingOrderApp is newIncomingTabApp with a as the ACL of both the
// handlers and the entity manager.
func newIncomingOrderApp(t *testing.T, a acl.ACL) *App {
	t.Helper()
	base := newOrderableRelationsTestApp(t, metamodel.OrderableIncoming)
	app := newAppFromParts(base.State().Cfg, base.State().Meta, newFixture(), appbuildtest.WithACL(a))
	setTestACL(t, app, a)
	seedIncomingFixture(t, app)
	return app
}

// patchIncomingOrder sends an explicit incoming order write of value for the
// edge source --has-step--> STP-001.
func patchIncomingOrder(app *App, source string, value float64) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/steps/STP-001/relations/has-step/"+source,
		strings.NewReader(fmt.Sprintf(`{"direction":"incoming","meta":{%q:%v}}`, metamodel.OrderPropertyIn, value)))
	rec := httptest.NewRecorder()
	app.write.handleV1UpdateRelation(rec, req, "step", "STP-001", "has-step", source)
	return rec
}

// incomingOrders maps each source to its edge's stored incoming order.
func incomingOrders(t *testing.T, st store.Store, relType, target string) map[string]any {
	t.Helper()
	out := map[string]any{}
	for r, err := range st.ListRelations(t.Context(), store.RelationQuery{To: target, Type: relType}) {
		require.NoError(t, err)
		out[r.From] = r.Properties[metamodel.OrderPropertyIn]
	}
	return out
}

// TestRelationUpdate_IncomingOrderRenumberChecksEverySource pins BUG-T0MFVJG:
// an explicit `_order_in` write that collapses a gap makes the manager
// renumber every edge into the target, which rewrites other sources' order
// values. As for a move, each of those sources must allow the update and the
// order field, or the write is refused with 403 and no value changes.
func TestRelationUpdate_IncomingOrderRenumberChecksEverySource(t *testing.T) {
	collapsed := 2 + entitymanager.OrderCollapseThreshold/2
	unchanged := map[string]any{"REC-Z": 1.0, "REC-X": 2.0, "REC-M": 3.0, "REC-Y": nil}
	tests := []struct {
		name     string
		acl      acl.ACL
		resolver FieldVerdictResolver
		value    float64
		wantCode int
		wantBody string
		want     map[string]any
	}{
		{
			name: "a source the principal may not update", acl: denyUpdateFrom{from: "REC-M"},
			value: collapsed, wantCode: http.StatusForbidden, want: unchanged,
		},
		{
			name: "a source whose order field is read-only", acl: acl.NopACL{}, resolver: orderInReadOnlyFor{id: "REC-M"},
			value: collapsed, wantCode: http.StatusForbidden, wantBody: "meta-read-only:has-step._order_in",
			want: unchanged,
		},
		{
			name: "every source allows the renumber", acl: acl.NopACL{}, value: collapsed, wantCode: http.StatusOK,
			want: map[string]any{"REC-X": 1.0, "REC-Z": 2.0, "REC-M": 3.0, "REC-Y": nil},
		},
		{
			name: "a write that collapses no gap needs no other source's grant", acl: denyUpdateFrom{from: "REC-M"},
			value: 2.5, wantCode: http.StatusOK,
			want: map[string]any{"REC-Z": 2.5, "REC-X": 2.0, "REC-M": 3.0, "REC-Y": nil},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := newIncomingOrderApp(t, tc.acl)
			if tc.resolver != nil {
				setTestResolver(t, app, tc.resolver)
			}
			rec := patchIncomingOrder(app, "REC-Z", tc.value)
			require.Equal(t, tc.wantCode, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), tc.wantBody)
			require.Equal(t, tc.want, incomingOrders(t, app.store, "has-step", "STP-001"))
		})
	}
}

// An edge whose source the principal cannot read is absent to the renumber,
// as to a move: its value does not make the write renumber, and a renumber
// among the other edges leaves it alone.
func TestRelationUpdate_IncomingOrderRenumberSkipsHiddenSource(t *testing.T) {
	tests := []struct {
		name  string
		value float64
		want  map[string]any
	}{
		{
			name: "collapse against the hidden edge only", value: 3 + entitymanager.OrderCollapseThreshold/2,
			want: map[string]any{
				"REC-Z": 3 + entitymanager.OrderCollapseThreshold/2, "REC-X": 2.0, "REC-M": 3.0, "REC-Y": nil,
			},
		},
		{
			name: "collapse among readable edges", value: 2 + entitymanager.OrderCollapseThreshold/2,
			want: map[string]any{"REC-X": 1.0, "REC-Z": 2.0, "REC-M": 3.0, "REC-Y": nil},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := newIncomingOrderApp(t, hideSourceACL{hidden: "REC-M"})
			rec := patchIncomingOrder(app, "REC-Z", tc.value)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, tc.want, incomingOrders(t, app.store, "has-step", "STP-001"))
		})
	}
}

// TestRelationsBulk_IncomingOrderRenumberChecksEverySource pins BUG-T0MFVJG
// on the relations wrapper of an entity PATCH: an `_order_in` upsert that
// collapses a gap meets the same order-field check as the single-relation
// PATCH, and is refused with 403 when one sibling's source may not write it.
func TestRelationsBulk_IncomingOrderRenumberChecksEverySource(t *testing.T) {
	collapsed := 2 + entitymanager.OrderCollapseThreshold/2
	tests := []struct {
		name     string
		resolver FieldVerdictResolver
		wantCode int
		want     map[string]any
	}{
		{
			name: "a sibling source's order field is read-only", resolver: orderInReadOnlyFor{id: "REC-M"},
			wantCode: http.StatusForbidden,
			want:     map[string]any{"REC-Z": 1.0, "REC-X": 2.0, "REC-M": 3.0, "REC-Y": nil},
		},
		{
			name: "every source allows the renumber", wantCode: http.StatusOK,
			want: map[string]any{"REC-X": 1.0, "REC-Z": 2.0, "REC-M": 3.0, "REC-Y": nil},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := newIncomingOrderApp(t, acl.NopACL{})
			if tc.resolver != nil {
				setTestResolver(t, app, tc.resolver)
			}
			body := fmt.Sprintf(`{"relations":{"has-step":{"data":[{"type":"step","id":"STP-001","meta":{%q:%v}}]}}}`,
				metamodel.OrderPropertyIn, collapsed)
			req := httptest.NewRequest(http.MethodPatch, "/api/v1/recipes/REC-Z", strings.NewReader(body))
			rec := httptest.NewRecorder()
			app.write.handleV1UpdateEntity(rec, req, "recipe", "recipes", "REC-Z")
			require.Equal(t, tc.wantCode, rec.Code, rec.Body.String())
			if tc.wantCode == http.StatusForbidden {
				require.Contains(t, rec.Body.String(), "meta-read-only:has-step._order_in")
			}
			require.Equal(t, tc.want, incomingOrders(t, app.store, "has-step", "STP-001"))
		})
	}
}
