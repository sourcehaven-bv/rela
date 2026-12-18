package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// proposingApp is the router walk fixture with a caller whose client baseline
// proposes.
func proposingApp(t *testing.T) (*App, http.Handler, *capturingAudit) {
	t.Helper()
	app := newHandlerTestApp(t)
	policy, err := acl.LoadPolicyBytes([]byte(`
roles:
  editor: {read: ["*"], create: ["*"], update: ["*"], delete: ["*"], permissions: ["git:sync"]}
assignments: {usr_bot: editor}
client_baselines:
  agents: {applies_to: [agent], writes: propose}
`))
	require.NoError(t, err)
	setTestACL(t, app, mustNewACL(t, policy, app.store))
	sink := &capturingAudit{}
	app.auditSink = sink
	app.SetPrincipalResolver(ChainResolvers(JWTPrincipalResolver(stubVerifier{
		validToken: "good", subject: "usr_bot", principalType: "agent",
	}, assertionHeader)))
	return app, app.NewRouter(), sink
}

func proposingRequest(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(assertionHeader, "good")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// graphSnapshot lists every row and version of the store.
func graphSnapshot(t *testing.T, st store.Store) []string {
	t.Helper()
	var out []string
	for e, err := range st.ListEntities(context.Background(),
		store.EntityQuery{Faces: store.InWorld(store.TrivialScope())}) {
		require.NoError(t, err)
		out = append(out, e.ID+" "+e.Type+" "+e.GetString("title")+" "+e.GetString("status"))
	}
	for r, err := range st.ListRelations(context.Background(), store.RelationQuery{}) {
		require.NoError(t, err)
		out = append(out, r.From+" "+r.Type+" "+r.To)
	}
	return out
}

// The methods the write mode test sends. CalDAV clients and go-webdav use
// the ones net/http has no name for; MKCALENDAR, LOCK, UNLOCK and ACL are
// methods no handler serves today, which the gate must refuse all the same.
var (
	readMethods = []string{
		http.MethodGet, http.MethodHead, http.MethodOptions, "PROPFIND", "REPORT",
	}
	writeMethods = []string{
		http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
		"PROPPATCH", "MKCOL", "MKCALENDAR", "COPY", "MOVE", "LOCK", "UNLOCK", "ACL",
	}
)

// computingRequests are the writing methods that change nothing, so the gate
// lets them through.
var computingRequests = map[string]bool{
	"POST /api/v1/_reconcile":                             true,
	"POST /api/v1/_reconcile?dry_run=true":                true,
	"POST /api/v1/_mcp":                                   true,
	"POST /api/v1/_mcp?dry_run=true":                      true,
	"PUT /api/v1/_events/nope/subscriptions":              true,
	"PUT /api/v1/_events/nope/subscriptions?dry_run=true": true,
	"POST /api/v1/tickets/?dry_run=true":                  true,
}

// TestWriteMode_EveryRouteRefuses sends every method to every API route as a
// proposing client. A writing method is refused unless it is one of the
// requests that only compute, and no request changes the graph.
// TestRouterWalk_EveryRegisteredRouteHasAProbe keeps the routes complete.
func TestWriteMode_EveryRouteRefuses(t *testing.T) {
	app, router, sink := proposingApp(t)
	before := graphSnapshot(t, app.store)
	for _, probe := range writeModeProbes() {
		sep := "?"
		if strings.Contains(probe.path, "?") {
			sep = "&"
		}
		for _, path := range []string{probe.path, probe.path + sep + "dry_run=true"} {
			for _, method := range writeMethods {
				rows, _ := sink.countAndLastOp()
				open := computingRequests[method+" "+path]
				assertWriteModeAnswer(t, router, method, path, open)
				if !open {
					count, op := sink.countAndLastOp()
					require.Equal(t, rows+1, count, "%s %s", method, path)
					assert.Equal(t, audit.OpDeniedWrite, op)
				}
			}
			if probe.skipWalk == skipSSE {
				continue
			}
			for _, method := range readMethods {
				assertWriteModeAnswer(t, router, method, path, true)
			}
		}
	}
	assert.Equal(t, before, graphSnapshot(t, app.store))
}

// writeModeProbes returns the first probe of each path.
func writeModeProbes() []routerWalkProbe {
	seen := map[string]bool{}
	var out []routerWalkProbe
	for _, probe := range routerWalkProbes {
		if !seen[probe.path] {
			seen[probe.path] = true
			out = append(out, probe)
		}
	}
	return out
}

// assertWriteModeAnswer sends one request as the proposing client and checks
// whether the write mode gate refuses it.
func assertWriteModeAnswer(t *testing.T, router http.Handler, method, path string, open bool) {
	t.Helper()
	rec := proposingRequest(router, method, path, `{"properties":{"title":"hijack"}}`)
	refused := rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), "proposal_mode")
	assert.Equal(t, !open, refused, "%s %s = %d %.120s", method, path, rec.Code, rec.Body)
}

// TestWriteMode_AffordancesShowNoLiveWrite pins what the UI offers.
func TestWriteMode_AffordancesShowNoLiveWrite(t *testing.T) {
	_, router, _ := proposingApp(t)
	rec := proposingRequest(router, http.MethodGet, "/api/v1/tickets/TKT-001", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"update":false`)
	assert.NotContains(t, rec.Body.String(), `"update":true`)
}

// TestWriteMode_WebhookRefuses covers the route outside /api/.
func TestWriteMode_WebhookRefuses(t *testing.T) {
	app, st, sink := hookACLApp(t, map[string]acl.ClientBaseline{
		"hooks": {AppliesTo: []string{principal.TypeWebhook}, Writes: "propose"},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/hooks/alert", strings.NewReader(`{"host":"db1"}`))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Content-Type", "application/json")
	app.NewRouter().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body)
	assert.Contains(t, rec.Body.String(), "proposal_mode")
	assert.Zero(t, countType(t, st, "incident"))
	recs := sink.Records()
	require.Len(t, recs, 1)
	assert.Equal(t, "system:webhook:alert", recs[0].Principal.User)
}

func TestWarnProposeWithoutJWTGate(t *testing.T) {
	policy := &acl.Policy{ClientBaselines: map[string]acl.ClientBaseline{
		"agents": {AppliesTo: []string{"agent"}, Writes: "propose"},
	}}
	tests := []struct {
		name     string
		policy   *acl.Policy
		verified bool
		want     bool
	}{
		{"no gate", policy, false, true},
		{"gate", policy, true, false},
		{"no policy", nil, false, false},
		{"webhooks only", &acl.Policy{ClientBaselines: map[string]acl.ClientBaseline{
			"hooks": {AppliesTo: []string{principal.TypeWebhook}, Writes: "propose"},
		}}, false, false},
		{"live baseline", &acl.Policy{ClientBaselines: map[string]acl.ClientBaseline{"a": {}}}, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			buf := captureWarnings(t)
			warnProposeWithoutJWTGate(tc.policy, tc.verified)
			assert.Equal(t, tc.want, strings.Contains(buf.String(), "NO effect"))
		})
	}
}
