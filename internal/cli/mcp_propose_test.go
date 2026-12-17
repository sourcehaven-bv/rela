package cli

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

const proposeSchema = `
entities:
  item:
    label: Item
    id_type: sequential
    id_prefix: ITEM-
    properties:
      title: {type: string, required: true}
relations:
  follows: {from: [item], to: [item]}
`

// proposeServer starts `rela mcp` over a new project, through its production
// wiring plus opts, and connects a client.
func proposeServer(
	t *testing.T, mode writemode.Mode, opts ...appbuild.Option,
) (*mcpServices, *mcpgo.ClientSession, func() error) {
	t.Helper()
	root := seedProject(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "metamodel.yaml"), []byte(proposeSchema), 0o600))
	for k, v := range backendtest.Env(t) {
		t.Setenv(k, v)
	}
	svc, err := newMCPServices(root, "", "", opts...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	srv, err := newStdioServer(svc, localIdentity{
		Principal: principal.Principal{User: "alice", Tool: principal.ToolMCP},
	}, mode)
	require.NoError(t, err)
	ts := httptest.NewServer(srv.HTTPHandler())
	t.Cleanup(ts.Close)
	client := mcpgo.NewClient(&mcpgo.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(t.Context(), &mcpgo.StreamableClientTransport{
		Endpoint: ts.URL, DisableStandaloneSSE: true,
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return svc, cs, func() error { return svc.reload(srv.ReloadDeps) }
}

var (
	proposalPattern = regexp.MustCompile(`of proposal (CS-\w+): (?:create|relate) \w+ (\S+)`)
	newItem         = map[string]any{"type": "item", "properties": map[string]any{"title": "New"}}
)

// proposeText calls a tool that must propose, and returns the changeset id
// and the target.
func proposeText(t *testing.T, cs *mcpgo.ClientSession, tool string, args map[string]any) (id, target string) {
	t.Helper()
	text, isErr := callText(t, cs, tool, args)
	require.False(t, isErr, text)
	found := proposalPattern.FindStringSubmatch(text)
	require.Len(t, found, 3, text)
	return found[1], found[2]
}

func itemCount(t *testing.T, svc *mcpServices) int {
	t.Helper()
	n, err := svc.current().Store().CountEntities(context.Background(), store.EntityQuery{Faces: store.AllFaces()})
	require.NoError(t, err)
	return n
}

// TestMCPStdio_Propose drives `rela mcp --propose` with a proposal store: one
// changeset per process until it is submitted, also across a schema reload,
// and nothing in the graph.
func TestMCPStdio_Propose(t *testing.T) {
	kept := appbuildtest.ProposalStore(t)
	svc, cs, reload := proposeServer(t, writemode.Propose, appbuild.WithProposals(kept))

	first, a := proposeText(t, cs, "create_entity", newItem)
	same, b := proposeText(t, cs, "create_entity", newItem)
	assert.Equal(t, first, same)
	assert.NotEqual(t, a, b)
	require.NoError(t, reload())
	same, _ = proposeText(t, cs, "create_relation", map[string]any{"from": b, "type": "follows", "to": a})
	assert.Equal(t, first, same)

	text, isErr := callText(t, cs, "show_changeset", map[string]any{"changeset": first})
	require.False(t, isErr, text)
	assert.Contains(t, text, `"change_count": 3`)
	text, isErr = callText(t, cs, "submit_changeset", map[string]any{"changeset": first})
	require.False(t, isErr, text)
	second, c := proposeText(t, cs, "create_entity", newItem)
	assert.NotEqual(t, first, second)
	assert.NotContains(t, []string{a, b}, c, "an id that a proposal holds is not given out again")

	stored, err := kept.Get(t.Context(), first, time.Now())
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusSubmitted, stored.Status)
	assert.Equal(t, "mcp-stdio", stored.Source)
	assert.Len(t, stored.Ops, 3)
	assert.Zero(t, itemCount(t, svc), "nothing is written to the graph")
	text, isErr = callText(t, cs, "lua_eval", map[string]any{"code": "return 1"})
	assert.True(t, isErr, text)
}

// TestMCPStdio_ProposeOff pins that production, which passes no option,
// refuses a proposing client, and that a live client writes as before.
func TestMCPStdio_ProposeOff(t *testing.T) {
	svc, cs, _ := proposeServer(t, writemode.Propose)
	text, isErr := callText(t, cs, "create_entity", newItem)
	assert.True(t, isErr)
	assert.Contains(t, text, writemode.Reason)
	assert.Zero(t, itemCount(t, svc))

	svc, cs, _ = proposeServer(t, writemode.Live, appbuild.WithProposals(appbuildtest.ProposalStore(t)))
	text, isErr = callText(t, cs, "create_entity", newItem)
	require.False(t, isErr, text)
	assert.NotContains(t, text, "PROPOSED")
	assert.Equal(t, 1, itemCount(t, svc))
}
