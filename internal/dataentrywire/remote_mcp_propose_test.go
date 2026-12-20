package dataentrywire_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/dataentrywire"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/script"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

const proposeSchema = `version: "1.0"
entities:
  ticket:
    label: Ticket
    id_prefix: "TKT-"
    id_type: sequential
    properties:
      title: {type: string}
      note: {type: string}
relations:
  blocks: {from: [ticket], to: [ticket]}
  follows: {from: [ticket], to: [ticket]}
`

// alice and bob may not write note, nor create a follows relation. A client
// of type agent proposes.
const proposePolicy = `roles:
  editor:
    read: [ticket]
    create: [ticket]
    update: [ticket]
    delete: [ticket]
    fields:
      ticket:
        - field: title
    relations:
      ticket:
        - relation: blocks
        - {relation: follows, create: false}
assignments:
  alice: editor
  bob: editor
client_baselines:
  agents: {applies_to: [agent, bot], writes: propose}
scope_grants:
  "tickets:read": {read: [ticket]}
`

const assertionHeader = "X-Auth-Assertion"

// stubTokens maps a token to the identity it asserts.
type stubTokens map[string]httpapi.AssertedIdentity

func (s stubTokens) VerifyAssertion(_ context.Context, raw string) (httpapi.AssertedIdentity, error) {
	id, ok := s[raw]
	if !ok {
		return httpapi.AssertedIdentity{}, errors.New("bad token")
	}
	return id, nil
}

// tokenTransport sends one token with every request.
type tokenTransport string

func (tt tokenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(assertionHeader, string(tt))
	return http.DefaultTransport.RoundTrip(r)
}

// remoteProposals is a rela-server with the remote MCP endpoint, as
// pkg/relaserver builds it, plus opts.
type remoteProposals struct {
	svc   *appbuild.Services
	url   string
	base  string
	audit *audit.Memory
}

func newRemoteProposals(t *testing.T, opts ...appbuild.Option) remoteProposals {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "schema.yaml", proposeSchema)
	writeFile(t, root, "acl.yaml", proposePolicy)
	writeFile(t, root, "app.yaml", "app:\n  name: Test\n")
	fsys := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.At(root, fsys)
	require.NoError(t, err)
	sink := audit.NewMemory()
	svc, err := appbuild.New(appbuild.Config{
		FS: fsys, Paths: paths, ScriptEngine: script.NewEngine(), Audit: sink,
		DatabaseURL: backendtest.DSN(t),
	}, opts...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	resolver, err := httpapi.ResolverFromServices(svc, appbuild.FlowEdits(svc))
	require.NoError(t, err)
	app, err := httpapi.NewApp(
		fsys, paths, svc.ProjectFiles(), svc.Templater(), svc.Meta(), svc.Store(), svc.Versions(),
		svc.EntityManager(), svc.Searcher(), svc.VisibleSearcher(), svc.ACL(),
		resolver, svc.Audit(), svc.State(), httpapi.UngatedCommandAuthorizer(), appbuild.CompiledWorlds(svc),
	)
	require.NoError(t, err)
	require.NoError(t, dataentrywire.Services(app, svc))
	agent := func(user string, scopes ...string) httpapi.AssertedIdentity {
		return httpapi.AssertedIdentity{Subject: user, PrincipalType: "agent", Scopes: scopes}
	}
	require.NoError(t, app.SetJWTGate(httpapi.JWTGateConfig{
		HeaderName: assertionHeader,
		Verifier: stubTokens{
			"alice": agent("alice"), "alice-scoped": agent("alice", "tickets:read"), "bob": agent("bob"),
			"alice-live": {Subject: "alice"},
			"alice-bot":  {Subject: "alice", PrincipalType: "bot"},
		},
	}))
	require.NoError(t, dataentrywire.RemoteMCP(app, svc, "test"))
	ts := httptest.NewServer(app.NewRouter())
	t.Cleanup(ts.Close)
	return remoteProposals{svc: svc, url: ts.URL + httpapi.MCPPath, base: ts.URL, audit: sink}
}

// callAs calls tool with token and returns the text and whether it is an
// error. Every call is its own session, as the endpoint is stateless.
func (r remoteProposals) callAs(t *testing.T, token, tool string, args map[string]any) (string, bool) {
	t.Helper()
	client := mcpgo.NewClient(&mcpgo.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(t.Context(), &mcpgo.StreamableClientTransport{
		Endpoint: r.url, DisableStandaloneSSE: true, HTTPClient: &http.Client{Transport: tokenTransport(token)},
	}, nil)
	require.NoError(t, err)
	defer func() { _ = cs.Close() }()
	res, err := cs.CallTool(t.Context(), &mcpgo.CallToolParams{Name: tool, Arguments: args})
	require.NoError(t, err)
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcpgo.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}

var remoteProposalPattern = regexp.MustCompile(`of proposal (CS-\w+): \w+ \w+ (\S+)`)

func (r remoteProposals) propose(t *testing.T, token, tool string, args map[string]any) (id, target string) {
	t.Helper()
	text, isErr := r.callAs(t, token, tool, args)
	require.False(t, isErr, text)
	found := remoteProposalPattern.FindStringSubmatch(text)
	require.Len(t, found, 3, text)
	return found[1], found[2]
}

func (r remoteProposals) refused(t *testing.T, token, tool string, args map[string]any) string {
	t.Helper()
	text, isErr := r.callAs(t, token, tool, args)
	require.True(t, isErr, text)
	return text
}

func (r remoteProposals) graph(t *testing.T) (entities, relations int) {
	t.Helper()
	ctx := context.Background()
	entities, err := r.svc.Store().CountEntities(ctx, store.EntityQuery{Faces: store.AllFaces()})
	require.NoError(t, err)
	relations, err = r.svc.Store().CountRelations(ctx, store.RelationQuery{})
	require.NoError(t, err)
	return entities, relations
}

// deniedRelations returns the denied-write records about a relation of relType.
// A database build writes them to its own log, after the call returns.
func (r remoteProposals) deniedRelations(t *testing.T, relType string) []audit.Record {
	t.Helper()
	records := r.audit.Records()
	if log := r.svc.AuditLog(); log != nil {
		entries, err := log.Records(t.Context(), 0, 1000)
		require.NoError(t, err)
		records = records[:0]
		for _, e := range entries {
			records = append(records, e.Record)
		}
	}
	var out []audit.Record
	for _, rec := range records {
		if rec.Op == audit.OpDeniedWrite && rec.Subject != nil && rec.Subject.RelationType == relType {
			out = append(out, rec)
		}
	}
	return out
}

func ticketArgs(extra map[string]any) map[string]any {
	args := map[string]any{"type": "ticket", "properties": map[string]any{"title": "New"}}
	maps.Copy(args, extra)
	return args
}

func TestRemoteMCP_Propose(t *testing.T) {
	kept := appbuildtest.ProposalStore(t)
	r := newRemoteProposals(t, appbuild.WithProposals(kept))
	seed := entity.New("TKT-001", "ticket")
	seed.SetString("title", "Stored")
	require.NoError(t, r.svc.Store().CreateEntity(context.Background(), seed))

	id, created := r.propose(t, "alice", "create_entity", ticketArgs(nil))
	named := map[string]any{"changeset": id}
	same, _ := r.propose(t, "alice", "create_relation",
		map[string]any{"from": created, "type": "blocks", "to": "TKT-001", "changeset": id})
	assert.Equal(t, id, same)
	other, _ := r.propose(t, "alice", "create_entity", ticketArgs(nil))
	assert.NotEqual(t, id, other, "a call without a changeset starts a new one")

	assert.Contains(t, r.refused(t, "alice", "update_entity",
		map[string]any{"id": "TKT-001", "properties": map[string]any{"note": "x"}, "changeset": id}), "note")
	assert.Contains(t, r.refused(t, "alice", "create_relation",
		map[string]any{"from": created, "type": "follows", "to": "TKT-001", "changeset": id}),
		"relation-affordance:not-creatable:follows")
	assert.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.Len(c, r.deniedRelations(t, "follows"), 1, "one denied write for the refused edge")
	}, 5*time.Second, 20*time.Millisecond)

	missing := map[string]any{"changeset": "CS-ZZZZZZ"}
	for _, token := range []string{"bob", "alice-scoped"} {
		for _, tool := range []string{"show_changeset", "submit_changeset", "withdraw_changeset"} {
			assert.Equal(t, r.refused(t, token, tool, missing), r.refused(t, token, tool, named), "%s %s", token, tool)
		}
		assert.Equal(t, r.refused(t, token, "create_entity", ticketArgs(missing)),
			r.refused(t, token, "create_entity", ticketArgs(named)), token)
		text, isErr := r.callAs(t, token, "show_changeset", nil)
		require.False(t, isErr, text)
		assert.NotContains(t, text, id)
	}

	text, isErr := r.callAs(t, "alice", "show_changeset", named)
	require.False(t, isErr, text)
	assert.Contains(t, text, `"change_count": 2`)
	text, isErr = r.callAs(t, "alice", "submit_changeset", named)
	require.False(t, isErr, text)
	text, isErr = r.callAs(t, "alice", "withdraw_changeset", map[string]any{"changeset": other})
	require.False(t, isErr, text)
	stored, err := kept.Get(t.Context(), id, time.Now())
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusSubmitted, stored.Status)
	assert.Equal(t, "mcp", stored.Source)
	entities, relations := r.graph(t)
	assert.Equal(t, 1, entities)
	assert.Zero(t, relations, "nothing is written to the graph")
}

func TestRemoteMCP_ProposeLiveClient(t *testing.T) {
	r := newRemoteProposals(t, appbuild.WithProposals(appbuildtest.ProposalStore(t)))
	assert.Contains(t, r.refused(t, "alice-live", "create_entity", ticketArgs(map[string]any{"changeset": "CS-ZZZZZZ"})),
		"nothing was written")
	entities, _ := r.graph(t)
	assert.Zero(t, entities)
	text, isErr := r.callAs(t, "alice-live", "create_entity", ticketArgs(nil))
	require.False(t, isErr, text)
	entities, _ = r.graph(t)
	assert.Equal(t, 1, entities)
}

// get sends a GET of path with token and decodes the JSON answer.
func (r remoteProposals) get(t *testing.T, token, path string) (status int, body map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.base+path, http.NoBody)
	require.NoError(t, err)
	req.Header.Set(assertionHeader, token)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	return resp.StatusCode, body
}

// TestChangesetAPI_RemoteMCP pins that a client in proposal mode sees over the
// HTTP API what it proposed over the MCP endpoint, with the proposal store
// that every assembly has, and that another client does not.
func TestChangesetAPI_RemoteMCP(t *testing.T) {
	r := newRemoteProposals(t)
	id, _ := r.propose(t, "alice", "create_entity", ticketArgs(nil))

	status, list := r.get(t, "alice", "/api/v1/_changesets/mine")
	require.Equal(t, http.StatusOK, status, list)
	found, ok := list["changesets"].([]any)
	require.True(t, ok, list)
	require.Len(t, found, 1)
	assert.Equal(t, id, found[0].(map[string]any)["id"])

	status, cs := r.get(t, "alice", "/api/v1/_changesets/mine/"+id)
	require.Equal(t, http.StatusOK, status, cs)
	assert.Len(t, cs["ops"], 1)

	theirs, _ := r.propose(t, "bob", "create_entity", ticketArgs(nil))
	status, other := r.get(t, "bob", "/api/v1/_changesets/mine")
	require.Equal(t, http.StatusOK, status, other)
	found, ok = other["changesets"].([]any)
	require.True(t, ok, other)
	require.Len(t, found, 1, "only bob's own")
	assert.Equal(t, theirs, found[0].(map[string]any)["id"])
	foreign, _ := r.get(t, "bob", "/api/v1/_changesets/mine/"+id)
	missing, _ := r.get(t, "bob", "/api/v1/_changesets/mine/CS-ZZZZZZ")
	assert.Equal(t, http.StatusNotFound, foreign)
	assert.Equal(t, missing, foreign)
}

// TestChangesetAPI_KeyedOnTypeAndScopes pins that the same user with other
// scopes, or with another principal type, does not read the changesets of the
// other, in both directions.
func TestChangesetAPI_KeyedOnTypeAndScopes(t *testing.T) {
	r := newRemoteProposals(t)
	ids := map[string]string{}
	for _, token := range []string{"alice", "alice-scoped", "alice-bot"} {
		ids[token], _ = r.propose(t, token, "create_entity", ticketArgs(nil))
	}
	for reader := range ids {
		for owner, id := range ids {
			status, _ := r.get(t, reader, "/api/v1/_changesets/mine/"+id)
			want := http.StatusNotFound
			if reader == owner {
				want = http.StatusOK
			}
			assert.Equal(t, want, status, "%s reads the changeset of %s", reader, owner)
		}
	}
}
