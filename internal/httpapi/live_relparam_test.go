package httpapi

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// TestLiveQuery_RelationParam pins that a live read with a relation param
// replays the param as the subscriber: a visible edge added or removed sends
// a frame, and an edge to a feature alice may not read sends none, not even
// to the subscription that names that feature.
func TestLiveQuery_RelationParam(t *testing.T) {
	env := newLiveEnv(t, func(app *App) {
		seedEntity(app, ticket1("one"))
		seedEntity(app, feature("FEAT-1", "shown"))
		seedEntity(app, feature("FEAT-2", "secret"))
		app.State().Cfg.Queries = map[string]dataentryconfig.Query{"by_feature": {
			EntityType: "ticket",
			Params: map[string]dataentryconfig.QueryParam{
				"feat": {Relation: "implements", Direction: dataentryconfig.DirectionOutgoing},
			},
		}}
		var policy acl.Policy
		require.NoError(t, yaml.Unmarshal([]byte(`
roles:
  viewer: {read: [ticket, {type: feature, when: "entity.title == 'shown'"}]}
assignments: {alice: viewer}
`), &policy))
		acltest.CompileRowConditions(t, &policy)
		setTestACL(t, app, mustNewACL(t, &policy, app.store))
	})
	c, conn := env.open(t, "alice")
	env.subscribe(t, "alice", conn,
		liveSubEntry{"shown", "/api/v1/tickets?query_id=by_feature&p.feat=FEAT-1"},
		liveSubEntry{"secret", "/api/v1/tickets?query_id=by_feature&p.feat=FEAT-2"},
	)
	liveQuiet(t, c)

	ctx := context.Background()
	hidden := entity.RelationKey{From: "TKT-1", Type: "implements", To: "FEAT-2"}
	_, err := env.app.store.CreateRelation(ctx, hidden, nil)
	require.NoError(t, err)
	liveQuiet(t, c)

	shown := entity.RelationKey{From: "TKT-1", Type: "implements", To: "FEAT-1"}
	_, err = env.app.store.CreateRelation(ctx, shown, nil)
	require.NoError(t, err)
	requireChanged(t, c, "shown")
	require.NoError(t, env.app.store.DeleteRelation(ctx, shown))
	requireChanged(t, c, "shown")
}
