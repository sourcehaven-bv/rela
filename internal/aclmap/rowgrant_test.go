package aclmap_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/aclmap"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

const rowGrantPolicy = `
roles:
  everyone:
    read: [{type: plan, when: "entity.privacy == 'everyone'"}]
  team:
    read: [{type: plan, when: "entity.privacy == 'team'"}]
    update: [plan]
  staff:
    read: [{type: plan, when: "entity.privacy == 'staff'"}]
assignments: {tim: team}
asserted_role_assignments: {idp-staff: staff}
`

func rowGrantEngine(t *testing.T) *aclmap.Engine {
	t.Helper()
	policy, err := acl.LoadPolicyBytes([]byte(rowGrantPolicy))
	require.NoError(t, err)
	acltest.CompileRowConditions(t, policy)
	ms := memstore.New()
	for id, privacy := range map[string]string{
		"P-all": "everyone", "P-team": "team", "P-staff": "staff", "P-own": "private",
	} {
		e := entity.New(id, "plan")
		e.SetString("privacy", privacy)
		require.NoError(t, ms.CreateEntity(context.Background(), e))
	}
	decl, err := acl.NewDeclarative(policy, aclstore.MustNewGraph(ms), ms)
	require.NoError(t, err)
	eng, err := aclmap.New(ms, decl, noDeclaredFaces)
	require.NoError(t, err)
	return eng
}

// The per-entity reports judge a conditional grant on the stored row.
func TestRowGrants_PerEntityReports(t *testing.T) {
	t.Parallel()
	eng, ctx := rowGrantEngine(t), context.Background()
	for id, want := range map[string]struct{ everyone, tim, claim, update bool }{
		"P-all":   {everyone: true, tim: true},
		"P-team":  {tim: true, update: true},
		"P-staff": {claim: true},
		"P-own":   {},
	} {
		who, err := eng.WhoCan(ctx, acl.VerbRead, id)
		require.NoError(t, err)
		require.Equal(t, want.everyone, who.Everyone.Granted, "everyone on %s", id)
		require.Equal(t, want.claim, len(who.Conditional) > 0, "claim on %s", id)

		read, err := eng.Can(ctx, "tim", acl.VerbRead, id)
		require.NoError(t, err)
		require.Equal(t, want.tim, read.Allowed, "tim reads %s", id)
		update, err := eng.Can(ctx, "tim", acl.VerbUpdate, id)
		require.NoError(t, err)
		require.Equal(t, want.update, update.Allowed, "tim updates %s", id)
	}
}

// The per-type reports name the condition and never show the grant as
// covering the whole type.
func TestRowGrants_PerTypeReports(t *testing.T) {
	t.Parallel()
	eng, ctx := rowGrantEngine(t), context.Background()

	res, err := eng.MapPrincipal(ctx, "tim", "", "", []string{"plan"})
	require.NoError(t, err)
	require.Len(t, res.Types, 1)
	plan := res.Types[0]
	require.NotContains(t, plan.Baseline, "read")
	require.NotContains(t, plan.Baseline, "update")
	require.Contains(t, plan.Conditional["read"], aclmap.RowGrant{Role: "team", When: "entity.privacy == 'team'"})
	require.Contains(t, plan.Conditional["update"], aclmap.RowGrant{Role: "team", When: "entity.privacy == 'team'"})

	full, err := eng.MapPrincipalFull(ctx, "tim", "", "", []string{"plan"}, aclmap.ClientView{},
		aclmap.Extras{Relations: []aclmap.RelationType{{Name: "blocks", From: []string{"plan"}}}})
	require.NoError(t, err)
	require.Equal(t, []aclmap.RelationAccess{{
		Relation: "blocks", Verbs: map[string][]string{}, Conditional: map[string][]string{"update": {"plan"}},
	}}, full.Relations)

	all, err := eng.MapAll(ctx, "", "", []string{"plan"})
	require.NoError(t, err)
	require.Len(t, all.EveryoneBaseline, 1)
	require.Empty(t, all.EveryoneBaseline[0].Verbs)
	require.Equal(t, map[string]string{"read": "entity.privacy == 'everyone'"}, all.EveryoneBaseline[0].Conditional)
}
