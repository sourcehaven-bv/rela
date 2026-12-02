//go:build sqlite

package appbuild_test

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/testutil/logtest"
)

// TestSQLiteCascadeDeleteRecordsRelationHistory pins the bug where a Lua
// rela.delete_entity(id, true) on an entity with an outgoing relation logged
// relation_version.record_failed and left the relation's history without its
// delete. No sweep runs, so the relation has no version row before the delete.
func TestSQLiteCascadeDeleteRecordsRelationHistory(t *testing.T) {
	t.Setenv("RELA_VERSION_SWEEP_INTERVAL", "1h")

	logs := logtest.Capture(t, slog.LevelWarn)

	root := t.TempDir()
	writeMetamodelBody(t, root, historyPolicyMetamodel)
	svc, err := discover(t, root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })

	ctx := boundAs(t, svc, principal.Principal{User: "alice", Tool: principal.ToolScheduler})
	var ids []string
	for _, title := range []string{"a", "b"} {
		e := entity.New("", "doc")
		e.SetString("title", title)
		created, createErr := svc.EntityManager().CreateEntity(ctx, e, entity.CreateOptions{})
		require.NoError(t, createErr)
		ids = append(ids, created.Entity.ID)
	}
	key := entity.RelationKey{From: ids[0], Type: "blocks", To: ids[1]}
	_, err = svc.EntityManager().CreateRelation(ctx, key, entity.RelationOptions{})
	require.NoError(t, err)

	var out strings.Builder
	rt := lua.NewWriter(svc.Scheduler().ScheduledLuaWriteDeps(), &out,
		lua.WithContext(ctx), lua.WithPrincipal(principal.From(ctx)))
	defer rt.Close()
	require.NoError(t, rt.RunString(`rela.delete_entity("`+ids[0]+`", true)`))

	require.NotContains(t, logs(), "relation_version.")
	versions, err := svc.Versions().ListRelationVersions(ctx, store.RelationHistoryQuery{Key: key})
	require.NoError(t, err)
	require.Len(t, versions, 1)
	last := versions[len(versions)-1]
	require.Equal(t, store.VersionOpDelete, last.Op)
	require.Equal(t, "cascade:delete-entity:"+ids[0], last.TriggeredBy)
}
