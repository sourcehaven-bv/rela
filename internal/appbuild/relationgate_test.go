package appbuild_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

const relationGateMetamodel = `version: "1.0"
entities:
  task:
    label: Task
    plural: tasks
    id_type: manual
    properties:
      title: {type: string}
relations:
  blocks: {label: blocks, from: [task], to: [task]}
  guards: {label: guards, from: [task], to: [task]}
  relates: {label: relates, from: [task], to: [task]}
`

// alice may not add or remove blocks, and may touch guards only from a task
// titled "open". The block does not name relates, which stays open.
const relationGatePolicy = `roles:
  editor:
    read: [task]
    create: [task]
    update: [task]
    delete: [task]
    relations:
      task:
        - relation: blocks
          create: false
          remove: false
        - relation: guards
          when: "entity.title == 'open'"
assignments:
  alice: editor
`

func relationGateServices(t *testing.T) *appbuild.Services {
	t.Helper()
	root := t.TempDir()
	writeMetamodelBody(t, root, relationGateMetamodel)
	writePolicy(t, root, relationGatePolicy)
	svc, err := appbuild.Discover(root, script.NewEngine(), backendtest.Options(t)...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	for id, title := range map[string]string{"T-1": "open", "T-2": "shut", "T-3": "open"} {
		e := entity.New(id, "task")
		e.SetString("title", title)
		require.NoError(t, svc.Store().CreateEntity(context.Background(), e))
	}
	_, err = svc.Store().CreateRelation(context.Background(), taskEdge("T-1", "blocks", "T-3"), nil)
	require.NoError(t, err)
	return svc
}

func taskEdge(from, typ, to string) entity.RelationKey {
	return entity.RelationKey{From: from, Type: typ, To: to}
}

func requireRule(t *testing.T, err error, rule string) {
	t.Helper()
	var d *affordances.FieldWriteError
	require.ErrorAs(t, err, &d)
	require.Equal(t, rule, d.RuleID())
}

// TestRelationGate_PolicyHoldsOnGatedHandle pins TKT-ZNS7V8 against a real
// policy: refused types, a `when:` on the source, and an unlisted type.
func TestRelationGate_PolicyHoldsOnGatedHandle(t *testing.T) {
	svc := relationGateServices(t)
	mgr := entitymanager.FieldGated(svc.EntityManager())
	alice := asAlice(t, svc)
	create := func(ctx context.Context, key entity.RelationKey) error {
		_, err := mgr.CreateRelation(ctx, key, entity.RelationOptions{})
		return err
	}

	requireRule(t, create(alice, taskEdge("T-1", "blocks", "T-2")), "relation-affordance:not-creatable:blocks")
	requireRule(t, mgr.DeleteRelation(alice, taskEdge("T-1", "blocks", "T-3")),
		"relation-affordance:not-removable:blocks")
	requireRule(t, create(alice, taskEdge("T-2", "guards", "T-1")), "relation-affordance:not-creatable:guards")
	require.NoError(t, create(alice, taskEdge("T-1", "guards", "T-2")))
	require.NoError(t, create(alice, taskEdge("T-1", "relates", "T-2")))
	require.NoError(t, mgr.DeleteRelation(alice, taskEdge("T-1", "relates", "T-2")))
}

// TestRelationGate_ScheduledLua: a scheduled script writing as alice cannot
// add or remove an edge her role refuses. The CLI's Lua can.
func TestRelationGate_ScheduledLua(t *testing.T) {
	svc := relationGateServices(t)
	run := func(deps lua.WriteDeps, code string) error {
		var out strings.Builder
		rt := lua.NewWriter(deps, &out, lua.WithContext(asAlice(t, svc)),
			lua.WithPrincipal(principal.From(asAlice(t, svc))))
		defer rt.Close()
		return rt.RunString(code)
	}
	const add = `rela.create_relation("T-1", "blocks", "T-2")`
	const remove = `rela.delete_relation("T-1", "blocks", "T-3")`

	scheduled := svc.Scheduler().ScheduledLuaWriteDeps()
	require.ErrorContains(t, run(scheduled, add), "relation-affordance:not-creatable:blocks")
	require.ErrorContains(t, run(scheduled, remove), "relation-affordance:not-removable:blocks")
	require.NoError(t, run(scheduled, `rela.create_relation("T-1", "relates", "T-2")`))
	ctx := context.Background()
	_, err := svc.Store().GetRelation(ctx, taskEdge("T-1", "blocks", "T-3"))
	require.NoError(t, err)
	_, err = svc.Store().GetRelation(ctx, taskEdge("T-1", "blocks", "T-2"))
	require.ErrorIs(t, err, store.ErrNotFound)

	require.NoError(t, run(svc.LuaWriteDeps(), add))
	require.NoError(t, run(svc.LuaWriteDeps(), remove))
}
