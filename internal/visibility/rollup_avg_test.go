package visibility_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/rollup"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

const rollupAvgMeta = `version: "1.0"
entities:
  risk:
    label: Risk
    id_prefix: "RIS-"
    properties:
      title: {type: string}
      avg_cost:
        type: decimal
        rollup: {via: treatedBy, avg: cost}
  plan:
    label: Plan
    id_prefix: "PLN-"
    properties:
      cost: {type: decimal, scale: 2}
      secret: {type: string}
relations:
  treats:
    from: [plan]
    to: [risk]
    inverse: treatedBy
`

// TestRollups_Avg pins an avg over related entities (TKT-A2SOOZZ) to the
// gate-before-fold rules: a hidden related row and a hidden value are left
// out of the sum and the count alike.
func TestRollups_Avg(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	meta, err := metamodel.Parse([]byte(rollupAvgMeta))
	if err != nil {
		t.Fatal(err)
	}
	set, err := rollup.Compile(meta)
	if err != nil {
		t.Fatal(err)
	}
	st := memstore.New()
	risk := entity.New("RIS-1", "risk")
	if err = st.CreateEntity(ctx, risk); err != nil {
		t.Fatal(err)
	}
	for id, cost := range map[string]string{"PLN-1": "1.00", "PLN-2": "2.50", "PLN-3": "10.00"} {
		e := entity.New(id, "plan")
		e.Properties["cost"] = cost
		if id == "PLN-3" {
			e.Properties["secret"] = "yes"
		}
		if err = st.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
		if _, err = st.CreateRelation(ctx, entity.RelationKey{From: id, Type: "treats", To: "RIS-1"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	noSecret := visibility.ReadQueryFunc(func(context.Context, string) (acl.ReadQueryResult, error) {
		return acl.ReadQueryResult{Query: &store.GraphQuery{
			EntityType: "plan",
			Props:      []store.PropPredicate{{Property: "secret", Op: store.PropEqual}},
		}}, nil
	})
	cases := []struct {
		name   string
		rows   visibility.ReadQueryProvider
		fields visibility.FieldScoper
		want   string
	}{
		{"everything readable", visibility.AllowAllReadQueries{}, visibility.NopRedactor{}, "map[avg_cost:4.5000]"},
		{"one plan unreadable", noSecret, visibility.NopRedactor{}, "map[avg_cost:1.7500]"},
		{"cost hidden", visibility.AllowAllReadQueries{}, gatedFields{"cost"}, "map[]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, nErr := visibility.NewRollups(set, st, tc.rows, tc.fields)
			if nErr != nil {
				t.Fatal(nErr)
			}
			got := r.Values(ctx, "risk", []entity.Ref{risk.Ref()}, store.TrivialScope(), nil)
			if fmt.Sprint(got["RIS-1"]) != tc.want {
				t.Errorf("Values = %v, want %v", got["RIS-1"], tc.want)
			}
		})
	}
}
