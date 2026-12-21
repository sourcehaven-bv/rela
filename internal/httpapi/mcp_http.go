package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/attachment"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// MCPPath is the mount point for the remote MCP endpoint.
//
// It lives under `/api/` on purpose: [isAPIPath] matches it, so the endpoint
// inherits the full request chain — `stampAuditPrincipal` →
// `requireVerifiedJWT` → `attachACLRequest` — with no middleware change. A
// mount outside `/api/` would silently bypass both the identity gate and the
// ACL, which is exactly the failure RR-P2M7 guards against for the bare
// `/api`.
const MCPPath = "/api/v1/_mcp"

// toolForPath returns the audit Tool for the surface a request arrived on:
// [principal.ToolMCP] for the remote MCP endpoint and its prefix and for the
// proposer's changeset routes (see isOwnChangesetsPath),
// [principal.ToolHalyard] for the Halyard UI, else [principal.ToolDataEntry]. The Tool must be decided before the
// [principal.VerifiedFrom] projection, which cannot be changed afterwards
// without dropping the asserted roles.
func toolForPath(p string) string {
	if p == MCPPath || strings.HasPrefix(p, MCPPath+"/") || isOwnChangesetsPath(p) {
		return principal.ToolMCP
	}
	if isHalyardPath(p) {
		return principal.ToolHalyard
	}
	return principal.ToolDataEntry
}

// isOwnChangesetsPath reports whether p is a proposer route of the
// changesets. Those show what was proposed over the MCP endpoint, and the
// key of a changeset includes the tool it was proposed with, so they are
// attributed to [principal.ToolMCP] too.
func isOwnChangesetsPath(p string) bool {
	return p == ownChangesetsPath || strings.HasPrefix(p, ownChangesetsPath+"/")
}

// isHalyardPath reports whether p is under [uihost.HalyardPath], whose
// requests are attributed to [principal.ToolHalyard].
func isHalyardPath(p string) bool { return strings.HasPrefix(p, uihost.HalyardPath+"/") }

// MCPHandlerFactory builds the MCP HTTP handler.
//
// It returns a plain [http.Handler], NOT an SDK server type: `internal/mcp`
// is the only component permitted to import the MCP go-sdk (arch-lint's
// `mcpgo` vendor grant), so the SDK type must not appear in this package's
// API. The wiring site owns the SDK entirely — protocol version, stateless
// mode, transport — and hands back something this package can serve.
//
// It is called ONCE at router construction, not per request. Per-request
// state (the verified principal, the ACL Request) travels on the request
// ctx, which the middleware chain has already populated by the time the
// returned handler runs; the handler resolves it per call. A per-request
// factory would rebuild the whole tool registry on every message for no
// benefit.
//
// Returning an error refuses to build the router at all, so a broken MCP
// wiring is a startup failure rather than a per-request 500 discovered later.
type MCPHandlerFactory func(host MCPHost) (http.Handler, error)

// MCPHost is what the App lends the remote MCP server so its attachment tools
// apply the same upload policy as the web path (TKT-R6U15C). Passed to the
// factory rather than exposed as App methods, since App is over its method
// load line.
type MCPHost struct {
	// AttachmentPolicy returns the current metamodel and the effective
	// per-attachment byte limit, from ONE schema snapshot. It is a function,
	// not a value, because the App reloads its schema at runtime: a value
	// captured at boot would keep MCP uploads on the old MIME allowlist,
	// scan and `max_attachment_bytes` after the operator changed them.
	AttachmentPolicy func() (*metamodel.Metamodel, int64)

	// AttachmentRunner runs scan/transform commands. It is the web path's
	// runner, so both share its bounded pool. Nil when the runner could not
	// be built; a configured scan then rejects the upload.
	AttachmentRunner attachment.CommandRunner

	// Attachments is the manager's attachment surface the App uses, so MCP
	// attachment writes, web uploads, copies and face deletes on one
	// property exclude each other.
	Attachments entitymanager.Attachments

	// AttachmentUploads is the App's upload bound, so MCP and web uploads
	// share one budget.
	AttachmentUploads *attachment.Limiter

	// SelectWorld returns the world name selects, for an MCP tool call that
	// names one. It applies the same lookup and world grant as `?world=` on
	// the data-entry API. Unlike that API it refuses a denied world with an
	// error rather than an empty result: world names and their readability
	// are already served by `list_worlds`, so the error discloses nothing,
	// and an agent needs to know why a world shows nothing.
	SelectWorld func(ctx context.Context, name string) (store.WorldScope, error)

	// WorldReadable reports whether the ctx principal may select name.
	WorldReadable func(ctx context.Context, name string) (bool, error)

	// DefaultWorld names the world a read that names none runs in. Read
	// per call because the schema hot-reloads.
	DefaultWorld func() string

	// Comments runs the data-entry API's comment operations for the MCP
	// comment tools (TKT-QIQO1W).
	//
	// Nil: commenting is off (no `comments:` block), and the tools are not
	// registered.
	Comments *MCPComments

	// Actions runs the data-entry API's action operations for the MCP action
	// tools (TKT-NW9QSN). Set whenever the App serves writes: the action set
	// reloads with app.yaml, so the tools exist even while it is
	// empty.
	//
	// Nil: the tools are not registered.
	Actions *MCPActions
}

// MCPWorlds is the host's world functions as methods, the shape the MCP
// server's world selector takes.
type MCPWorlds struct{ host MCPHost }

// Worlds returns h's world functions as an [MCPWorlds].
func (h MCPHost) Worlds() MCPWorlds { return MCPWorlds{host: h} }

// SelectWorld calls [MCPHost.SelectWorld].
func (w MCPWorlds) SelectWorld(ctx context.Context, name string) (store.WorldScope, error) {
	return w.host.SelectWorld(ctx, name)
}

// WorldReadable calls [MCPHost.WorldReadable].
func (w MCPWorlds) WorldReadable(ctx context.Context, name string) (bool, error) {
	return w.host.WorldReadable(ctx, name)
}

// DefaultWorld calls [MCPHost.DefaultWorld].
func (w MCPWorlds) DefaultWorld() string { return w.host.DefaultWorld() }

// mcpHost builds the [MCPHost] for this App.
func mcpHost(a *App) MCPHost {
	return MCPHost{
		AttachmentPolicy: func() (*metamodel.Metamodel, int64) {
			s := a.schema.Current()
			return s.Meta, maxAttachmentBytes(s)
		},
		AttachmentRunner:  a.attachmentRunner,
		Attachments:       a.attachmentOwner,
		AttachmentUploads: a.attachmentUploads,
		SelectWorld: func(ctx context.Context, name string) (store.WorldScope, error) {
			return mcpSelectWorld(ctx, a, name)
		},
		WorldReadable: func(ctx context.Context, name string) (bool, error) {
			return mcpWorldReadable(ctx, a, name)
		},
		DefaultWorld: func() string { return effectiveDefaultWorld(a) },
		Comments:     mcpComments(a.comments),
		Actions:      mcpActions(a.write),
	}
}

// mcpWorldGate returns ctx with a read gate over the acl.Request on ctx.
// attachACLRequest builds the same gate once per call; the MCP watch tool
// replaces the Request on every pass (Deps.Rebind), and a world check through
// the gate attached up front would keep the roles cached at call start.
// Without a usable Request for a's policy, ctx keeps the gate
// attachACLRequest attached.
func mcpWorldGate(ctx context.Context, a *App) context.Context {
	d, ok := a.acl.(*acl.Declarative)
	if !ok || d == nil {
		return ctx
	}
	r, err := d.RequestFrom(ctx)
	if err != nil {
		return ctx
	}
	gate, err := newACLReadGate(r)
	if err != nil { // coverage-ignore: newACLReadGate only fails on a nil Request
		return ctx
	}
	return withReadGate(ctx, gate)
}

// mcpSelectWorld resolves name for the ctx principal.
func mcpSelectWorld(ctx context.Context, a *App, name string) (store.WorldScope, error) {
	handle, err := resolveNamedWorld(mcpWorldGate(ctx, a), a.worlds, name, effectiveDefaultWorld(a))
	switch {
	case errors.Is(err, errWorldUnknown):
		return store.WorldScope{}, fmt.Errorf("no such world %q; list_worlds names the worlds", name)
	case errors.Is(err, errWorldDenied):
		return store.WorldScope{}, fmt.Errorf("world %q is not readable by you", name)
	case err != nil:
		slog.ErrorContext(ctx, "mcp: resolving a world failed", "world", name, "error", err)
		return store.WorldScope{}, fmt.Errorf("world %q could not be resolved; the cause is in the server log", name)
	}
	return handle.scope, nil
}

// mcpWorldReadable reports whether the ctx principal may select name. An
// unknown world is not readable.
func mcpWorldReadable(ctx context.Context, a *App, name string) (bool, error) {
	_, err := resolveNamedWorld(mcpWorldGate(ctx, a), a.worlds, name, effectiveDefaultWorld(a))
	switch {
	case errors.Is(err, errWorldUnknown), errors.Is(err, errWorldDenied):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}

// SetRemoteMCP enables the remote MCP endpoint, which is off by default. It
// must be called before [App.NewRouter].
//
// It refuses at startup a nil factory, a factory that errors, and a missing
// JWT gate. The endpoint needs a CSRF exemption, which is only sound while
// rela verifies a required bearer token; without the gate it would publish an
// unauthenticated write surface under NopACL. The MCP SDK's DNS-rebinding
// guard is disabled on the same grounds, so relaxing this must re-enable it.
func (a *App) SetRemoteMCP(factory MCPHandlerFactory) error {
	if factory == nil {
		return errors.New("dataentry: remote MCP requires a non-nil handler factory")
	}
	if a.jwtGate == nil {
		return errors.New("dataentry: remote MCP requires verified JWT identity " +
			"(-jwt-issuer/-jwt-audience/-jwt-jwks-url): the endpoint is CSRF-exempt " +
			"because MCP clients send no Origin, and that exemption is only sound " +
			"while rela verifies a bearer token itself. Header identity fails open " +
			"to \"unknown\". See docs/server-security.md")
	}
	h, err := factory(mcpHost(a))
	if err != nil {
		return fmt.Errorf("dataentry: building the MCP handler: %w", err)
	}
	if h == nil {
		return errors.New("dataentry: the MCP handler factory returned a nil handler")
	}
	a.mcpHandler = h
	return nil
}

// registerMCPRoute mounts h at [MCPPath], or registers nothing when h is nil
// — so an upgraded server that did not opt in has no such route at all
// (absent, not 403).
//
// A plain function rather than a method on App: it needs one handler, not the
// aggregate, and App is already over its god-object load line
// (TKT-N0IKN9). Taking the dependency as a parameter keeps it off the count.
func registerMCPRoute(mux *http.ServeMux, h http.Handler) {
	if h == nil {
		return
	}
	mux.Handle(MCPPath, h)
}
