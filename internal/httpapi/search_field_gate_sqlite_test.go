//go:build sqlite

package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// TestAsOf_SQLite_SearchGroupsUseHistoricalRule (BUG-BINAR2): a role
// conferred by a relation shows status on a live read but not on an as-of
// read, which resolves only global roles. A grouped search at the instant
// must not count status values in the store, or it would disclose the value
// the as-of read redacts.
func TestAsOf_SQLite_SearchGroupsUseHistoricalRule(t *testing.T) {
	const aclYAML = `
roles:
  owner:
    read: [ticket]
  auditor:
    permissions: [history:read]
  clerk:
    read: [ticket]
    visible:
      ticket:
        - field: title
role_relations:
  owns:
    confers: owner
assignments:
  alice: auditor
`
	ctx := context.Background()
	st := sqliteStore(t)
	app := buildPolicyApp(t, aclYAML, nil, appbuildtest.WithStore(st))
	tkt := entity.New("TKT-1", "ticket")
	tkt.Properties = map[string]any{"title": "Owned", "status": "in_progress"}
	require.NoError(t, st.CreateEntity(ctx, tkt))
	owns := entity.RelationKey{From: "alice", Type: "owns", To: "TKT-1"}
	_, err := st.CreateRelation(ctx, owns, &store.RelationData{})
	require.NoError(t, err)
	vs, ok := st.(store.VersionServiceProvider)
	require.True(t, ok)
	require.NoError(t, vs.VersionStore().WriteRelationVersion(ctx, store.RelationVersionInput{
		Key: owns, Op: store.VersionOpCreate, SchemaHash: "schema-1", Projection: []byte(`{"v":1}`),
	}))
	time.Sleep(10 * time.Millisecond)
	at := time.Now()
	time.Sleep(10 * time.Millisecond)

	app.SetPrincipalResolver(EnvPrincipalResolver())
	t.Setenv(envDataEntryUser, "alice")
	get := func(path string, q url.Values) *httptest.ResponseRecorder {
		q.Set(AsOfParam, at.Format(time.RFC3339Nano))
		rec := httptest.NewRecorder()
		uiRouter(app).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path+"?"+q.Encode(), http.NoBody))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return rec
	}

	require.NotContains(t, get("/api/v1/tickets/TKT-1", url.Values{}).Body.String(), "in_progress",
		"control: the as-of read redacts status")
	grouped := get("/api/v1/_search", url.Values{"q": {"type:ticket"}, "group_by": {"status"}}).Body.String()
	require.Contains(t, grouped, "TKT-1")
	require.NotContains(t, grouped, "in_progress", "the grouped count discloses the redacted status")
}
