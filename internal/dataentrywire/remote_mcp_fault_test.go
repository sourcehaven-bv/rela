package dataentrywire

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/attachment"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	relamcp "github.com/Sourcehaven-BV/rela/internal/mcp"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/templating"
)

// pqFault is the text of a postgres fault that names the tenant schema, a
// table and the SQLSTATE. None of it may reach a remote MCP client.
const pqFault = `pq: relation "tenant_42.entities" does not exist (SQLSTATE 42P01)`

// faultStore is a store whose writes fail with pqFault.
type faultStore struct{ store.Store }

func (faultStore) Tx(context.Context, func(store.Store) error) error { return errors.New(pqFault) }

func (faultStore) CreateEntity(context.Context, *entity.Entity) error { return errors.New(pqFault) }

func (faultStore) UpdateEntity(context.Context, *entity.Entity) error { return errors.New(pqFault) }

func (faultStore) UpdateEntityIf(context.Context, *entity.Entity, store.UpdateCondition) (store.EntityVersion, error) {
	return "", errors.New(pqFault)
}

func (faultStore) DeleteFamily(context.Context, string, bool) (*store.DeleteResult, error) {
	return nil, errors.New(pqFault)
}

func (faultStore) DeleteFace(context.Context, entity.Ref) (*store.DeleteResult, error) {
	return nil, errors.New(pqFault)
}

// faultSearcher is a searcher whose every query fails with pqFault.
type faultSearcher struct{}

func (faultSearcher) Search(context.Context, search.Query) iter.Seq2[search.Hit, error] {
	return func(yield func(search.Hit, error) bool) { yield(search.Hit{}, errors.New(pqFault)) }
}

type nopTemplater struct{}

func (nopTemplater) EntityTemplate(context.Context, string, string) (*templating.Template, error) {
	return nil, nil //nolint:nilnil // no template is not an error
}

func (nopTemplater) RelationTemplate(context.Context, string) (*templating.Template, error) {
	return nil, nil //nolint:nilnil // no template is not an error
}

// TestRemoteMCP_BackendFaultHidesText pins BUG-M480G3G. A remote MCP tool
// call whose store write or search fails with a postgres error answers the
// fixed internal-error text over HTTP, and none of the fault's text. A
// refusal of the call's own arguments keeps its text.
func TestRemoteMCP_BackendFaultHidesText(t *testing.T) {
	svc := fieldGateMCPServices(t)
	seed := entity.New("TKT-001", "ticket")
	seed.SetString("title", "Charlie")
	if err := svc.Store().CreateEntity(context.Background(), seed); err != nil {
		t.Fatalf("seed: %v", err)
	}
	cs := faultMCPSession(t, svc)

	calls := map[string]map[string]any{
		"update_entity":   {"id": "TKT-001", "properties": map[string]any{"title": "Delta"}},
		"create_entity":   {"type": "ticket", "properties": map[string]any{"title": "Echo"}},
		"delete_entity":   {"id": "TKT-001"},
		"search_entities": {"query": "Charlie"},
	}
	for tool, args := range calls {
		t.Run(tool, func(t *testing.T) {
			res := callTool(t, cs, tool, args)
			text := toolText(res)
			if !res.IsError {
				t.Fatalf("%s succeeded over a failing backend: %s", tool, text)
			}
			if strings.Contains(text, "tenant_42") || strings.Contains(text, "SQLSTATE") || strings.Contains(text, "pq:") {
				t.Errorf("%s result leaks the backend fault: %s", tool, text)
			}
			if !strings.Contains(text, "internal error") {
				t.Errorf("%s result = %q, want the internal-error text", tool, text)
			}
		})
	}

	refused := callTool(t, cs, "update_entity", map[string]any{"properties": map[string]any{"title": "x"}})
	if want := `required argument "id" not found`; !refused.IsError || toolText(refused) != want {
		t.Errorf("argument refusal = %q, want %q", toolText(refused), want)
	}
}

// faultMCPSession serves the remote MCP server over HTTP as
// [aliceMCPSession] does, with its writes going through a manager over
// [faultStore] and its search through [faultSearcher].
func faultMCPSession(t *testing.T, svc *appbuild.Services) *mcpgo.ClientSession {
	t.Helper()
	host := testHost(t, svc)
	host.AttachmentUploads = attachment.NewLimiter(attachment.DefaultMaxUploads)
	deps, err := RemoteMCPDeps(svc, host)
	if err != nil {
		t.Fatalf("RemoteMCPDeps: %v", err)
	}
	mgr, err := entitymanager.New(entitymanager.Deps{
		Store: faultStore{svc.Store()}, Meta: svc.Meta(), Templater: nopTemplater{}, Audit: audit.Nop{},
		ACL: acl.NopACL{}, Transitions: transitions.NoTransitions(), FieldGate: entitymanager.AllowAllFieldGate{},
		AnchorGuard: entitymanager.NopAnchorGuard{},
	})
	if err != nil {
		t.Fatalf("entitymanager.New: %v", err)
	}
	deps.Writes.EntityManager = mgr
	deps.Reads.Searcher = faultSearcher{}
	srv, err := relamcp.NewServer(deps, "test", relamcp.WithPrincipal(principal.Principal{
		User: principal.SystemUser(), Tool: principal.ToolMCP,
	}))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	inner := srv.HTTPHandler()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner.ServeHTTP(w, r.WithContext(boundCtxFrom(r.Context(), t, svc, "alice")))
	}))
	t.Cleanup(ts.Close)

	client := mcpgo.NewClient(&mcpgo.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(context.Background(), &mcpgo.StreamableClientTransport{
		Endpoint: ts.URL, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func callTool(t *testing.T, cs *mcpgo.ClientSession, name string, args map[string]any) *mcpgo.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcpgo.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}
