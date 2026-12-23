// Package mcp implements the Model Context Protocol server exposed by
// `rela mcp` over stdio.
//
// The server exposes rela's capabilities to AI assistants:
//
//   - Tools for entity/relation CRUD, graph trace/path, analysis (orphans,
//     cardinality, properties, validations, unique, schema usage), schema
//     introspection, and Lua execution. Registered in tools.go (grep AddTool).
//   - Resources: rela://metamodel, rela://entity/{type}/{id},
//     rela://relation/{from}/{type}/{to}
//   - Prompts: analyze-traceability, review-orphans, summarize-project,
//     review-entity
//   - A file watcher over entities/, relations/, and the schema file with
//     a 200ms debounce; tests that exercise the watcher must wait past it
//     (see watcher.go).
//
// The server handles its own project init (discovery, metamodel load,
// store wiring) independently from the standard CLI PersistentPreRunE.

// coverage-ignore: MCP server - tested via integration tests
package mcp

import (
	"context"
	"errors"
	"iter"
	"log/slog"
	"net/http"
	"strings"
	"time"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/natsort"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/tracer"
	"github.com/Sourcehaven-BV/rela/internal/validator"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// Deps is the focused bundle of backend services the MCP server needs.
// Every field is a domain type — the server holds no reference to any
// composition-root aggregate, so `internal/mcp` does not import
// `internal/appbuild` (enforced by arch-lint). The wiring site
// (`internal/cli`) constructs a Deps from focused services and supplies
// it to [NewServer]; tests build a Deps literal directly.
type Deps struct {
	// Reads holds the gated graph readers; see [ReadDeps].
	Reads ReadDeps
	// Writes holds the entity writer and the proposal writer; see [WriteDeps].
	Writes WriteDeps
	Meta   *metamodel.Metamodel
	Config config.Loader
	// Lua backs the lua_* tools; see [LuaDeps].
	Lua         LuaDeps
	Watcher     Watcher
	Attachments AttachmentDeps
	// Comments backs the comment tools (TKT-QIQO1W); see [CommentDeps].
	Comments CommentDeps
	// Commands backs the action and conversion tools; see [CommandDeps].
	Commands CommandDeps
	// Watch backs the watch tool. Both of its fields are required.
	Watch WatchDeps

	// Leases backs the lease tools, the lease show_entity carries, and the
	// lease wake of watch.
	//
	// Nil: accepted. No lease tool is registered, show_entity carries no
	// lease, and watch wakes on store changes only. Wiring assigns it only
	// when the service exists, so a typed nil never reaches the interface.
	//
	// The lease tools are registered once, by [NewServer]. A reload that
	// takes Leases from nil to non-nil does not add them; one that takes it
	// to nil leaves them answering that leases are off. A watch reads
	// Leases when it starts, so a Configure save that builds a new lease
	// hub leaves an already-waiting watch subscribed to the old hub until
	// its timeout.
	Leases LeaseService

	// Records backs the record tools (TKT-EV8U8T4). The service gates every
	// read on the owner, so a hidden owner's rows are neither listed nor
	// folded.
	//
	// Nil: accepted. No record tool is registered. Wiring assigns it only
	// when the service exists, so a typed nil never reaches the interface.
	// The tools are registered once, by [NewServer]; a reload that takes
	// Records to nil leaves them answering that the project has no record
	// types.
	Records RecordService

	// BindIdentity is the request-edge step the server runs after it stamps
	// its fallback principal (see [WithPrincipal]): it resolves that
	// principal once and attaches its ACL request scope to the call's ctx.
	// It travels in Deps so a reload swaps it together with the readers it
	// must match. A call whose ctx already carries an identity is left
	// alone; its transport resolved it. An error from it fails the call.
	//
	// Nil: accepted, for a wiring whose ACL has no request scope or whose
	// transport always stamps the identity.
	BindIdentity func(context.Context) (context.Context, error)

	// Channels backs the channel tools and the read_channel wake of watch;
	// see [ChannelDeps].
	Channels ChannelDeps
}

// ReadDeps holds the gated graph readers of [Deps], and the worlds they read
// in. The readers come from one [appbuild.Services.GatedReads]
// bundle, so they all apply the same gate.
type ReadDeps struct {
	// Store is the READ handle for every MCP read surface — tools,
	// resources, prompts and analyze alike. It is deliberately
	// the narrow [GraphReader], not `store.Store`: writes go through
	// EntityManager, so MCP never needs the wide composite, and typing
	// the field this way makes an ungated raw read *unavailable* rather
	// than merely discouraged (the TKT-80EWGM "make the mistake
	// impossible" pattern, applied to reads).
	//
	// The wiring site decides what this is. Both wirings pass
	// [appbuild.Services.GatedReads]' reader. Under `rela mcp` (stdio)
	// with no acl.yaml that is [visibility.Unrestricted]: the filesystem
	// is the trust boundary there, so a gate would defend nothing, but
	// addresses still resolve the same way. Under a policy it is a
	// visibility-wrapped reader that resolves the ctx principal per call.
	// Either way the handlers are identical; gating is entirely a wiring
	// decision (DEC-ZBI39P).
	Store GraphReader
	// Related computes over an entity's related rows; see [RelatedReads].
	Related   RelatedReads
	Tracer    tracer.Tracer
	Searcher  search.Searcher
	Validator validator.Validator
	// World is the world the list and count surfaces (list_entities, the
	// schema resource's counts, the overview prompt, search) read in when a
	// call names none. It is required; wiring passes
	// worlds.Compiled.DefaultWorld.
	World store.WorldScope
	// Families selects one row per entity whichever face it stores, for the
	// schema analysis counts. It is required; wiring passes
	// worlds.Compiled.Families. It is never a read world.
	Families store.WorldScope

	// Worlds lets a read tool name the world it reads in, and serves
	// list_worlds.
	//
	// Nil: accepted. The stdio server does not resolve worlds, so a tool
	// call naming a world other than the generated `default` is refused
	// there.
	Worlds WorldSelector
}

// WriteDeps holds the entity writer and the proposal writer. The wiring site
// takes both fields from the same proposal bundle when proposals are on.
type WriteDeps struct {
	// EntityManager is the write path of the entity and relation tools.
	EntityManager EntityWriter
	// Proposals backs the writes of a client in proposal mode and the
	// changeset tools. Wiring that sets it passes an EntityManager that
	// sends the writes of such a client to the same proposals.
	//
	// Nil: accepted. Such a client is refused every write, no changeset tool
	// is registered and no tool takes a `changeset`. Wiring assigns it only
	// when the service exists. A reload that takes it to nil makes the
	// registered tools refuse.
	Proposals ProposalWriter
}

// CommandDeps groups the tools that run a schema-declared command on an
// entity: data-entry actions and type conversions.
type CommandDeps struct {
	// Actions backs list_actions and run_action (TKT-NW9QSN).
	//
	// Nil: accepted. The tools are then not registered, as under stdio
	// `rela mcp`, which has no signed-in caller to run an action as.
	Actions ActionRunner
	// Conversions backs list_conversions and convert_entity.
	//
	// Nil: accepted. The tools are then not registered.
	Conversions Converter
}

// LuaDeps backs the lua_* tools, which exist only when the server is built
// [WithLuaTools]. A wiring that does not pass that option leaves it zero.
//
// Nil: Cache is accepted; a nil cache is the "no cache" signal that
// lua.WithCache tolerates.
//
// ProjectRoot is the absolute project root, used by the lua tools to
// resolve relative script paths. It is the only piece of the project
// context MCP consumes — passing the string instead of a
// `*project.Context` keeps that type from leaking into MCP test stubs.
type LuaDeps struct {
	WriteDeps   lua.WriteDeps
	Cache       *lua.Cache
	ProjectRoot string
}

// RelatedReads computes over an entity's related rows under the caller's
// gate. Both come from the same gated read bundle as [ReadDeps.Store].
type RelatedReads struct {
	// Conditions lets the store answer a list_entities filter (TKT-Z099FGY).
	// The wiring site supplies one that lowers for the reader behind
	// [ReadDeps.Store], which gates the traversals.
	//
	// Nil: accepted. list_entities then refuses every filter.
	Conditions ConditionLowerer
	// Rollups computes the roll-up properties (TKT-6I2OPG) show_entity
	// serves.
	//
	// Nil: accepted. show_entity then serves no roll-up values; a value
	// stored under a roll-up name is still dropped.
	Rollups RollupReader
}

// WatchDeps is what the watch tool needs beyond the read surface.
type WatchDeps struct {
	// Changes pokes the watch tool when the store changes. Required; both
	// wirings pass the store. It is read once per watch call.
	Changes ChangeSource
	// Rebind returns ctx with read access resolved again for its principal,
	// so a watch does not reuse an upstream [acl.Request] whose cached roles
	// may be stale. Required; wiring passes
	// [appbuild.GatedReadBundle.Rebind].
	Rebind func(context.Context) (context.Context, error)
	// ChannelPoll is how often a watch with a read_channel or list_comments
	// target replays those targets without a wake, to see posts and
	// comments made in another process: rela-server, the CLI, another node.
	// Zero means 2 seconds.
	ChannelPoll time.Duration
}

// GraphReader is the read capability MCP requires of its store — the exact
// set the handlers call, declared here at the CALL SITE rather than reused
// from `store.Store`, which is a ten-interface composite (CRUD, attachments,
// watching, transactions) MCP has no business holding.
//
// It is split deliberately. The three ENTITY/RELATION reads are the gated
// surface: they return rows, so a wiring may substitute a decorator that
// hides some. The two COUNTS are [GraphCounter], kept separate because a
// type-wide count is structural: it discloses how many rows of a declared type
// exist, not which ones. A count about ONE entity is not structural, since it
// reveals that entity's hidden neighbors, so cardinality analysis folds its
// counts from ListRelationsStrict instead (TKT-5LW875).
//
// A raw `store.Store` does NOT satisfy it: Resolve and Family are resolver
// reads, which the visibility readers provide. That keeps a raw read of the
// zero coordinate, which a faced type does not have, out of every handler.
type GraphReader interface {
	GraphCounter

	// Resolve reads one face through the resolver
	// ([visibility.Resolver.Address]). addr is an entity ADDRESS: `ID@face`
	// reads that face, and a bare id reads the face the reader's world
	// resolves it to. A faced type misses by bare id in the default world
	// until TKT-7IZHP0. Every miss is [store.ErrNotFound].
	Resolve(ctx context.Context, addr string) (*entity.Entity, error)

	// Family reports which faces of the bare id the caller may read, from
	// headers only ([visibility.Resolver.Family]). It answers entity-level
	// questions: does the entity exist for this caller, before a write or a
	// traversal names it.
	Family(ctx context.Context, id string) (visibility.Family, bool, error)

	// WriteTarget resolves addr to the one face a face-level write edits
	// ([visibility.Resolver.WriteTarget]). Every miss is
	// [store.ErrNotFound]; a bare id that picks no single face is a
	// [*visibility.AmbiguousAddressError] naming the readable faces.
	WriteTarget(ctx context.Context, addr string) (entity.Ref, error)

	// ResolveHeaders answers Resolve and Family for a batch of addresses,
	// from headers only, in a cost that does not grow with len(refs)
	// ([visibility.Resolver.ResolveHeaders]). A miss is absent.
	ResolveHeaders(ctx context.Context, refs []entity.Ref) map[entity.Ref]visibility.ResolvedHeader

	// ResolveHeadersErr is ResolveHeaders with a failed header read
	// returned ([visibility.Resolver.ResolveHeadersErr]), for a caller that
	// must not answer a store fault as "nothing is readable".
	ResolveHeadersErr(ctx context.Context, refs []entity.Ref) (map[entity.Ref]visibility.ResolvedHeader, error)
	ListEntities(ctx context.Context, q store.EntityQuery) iter.Seq2[*entity.Entity, error]
	// GetRelation reads the edge at k, tail included. It answers not-found
	// unless the caller may read both endpoints and, for a content edge, the
	// tail face itself.
	GetRelation(ctx context.Context, k entity.RelationKey) (*entity.Relation, error)
	ListRelations(ctx context.Context, q store.RelationQuery) iter.Seq2[*entity.Relation, error]

	// ListRelationsStrict is ListRelations with a gate fault returned as an
	// error instead of hiding the edges it touches. Aggregates fold from it,
	// so a fault never reads as a missing relation (TKT-5LW875).
	ListRelationsStrict(ctx context.Context, q store.RelationQuery) iter.Seq2[*entity.Relation, error]

	// MentionedBy pages the readable entities whose body mentions target
	// as an `id` code span ([visibility.Resolver.MentionedBy]).
	MentionedBy(ctx context.Context, target, after string, limit int) (visibility.MentionPage, error)

	// ListEntityPage reads one page of a type's readable rows, without
	// bodies, and the number of rows the query matches for the caller
	// ([visibility.ScriptReader.ListEntityPage]). Both run in the store, so
	// list_entities costs a page, not the type.
	ListEntityPage(ctx context.Context, q visibility.PageQuery) (visibility.EntityPage, error)
}

// ConditionLowerer rewrites a list_entities filter as a page filter,
// declared here at the call site. It also stamps the query identity, so
// `current_user` binds to the caller.
type ConditionLowerer interface {
	// StampQueryIdentity returns ctx with the caller's query identity
	// stamped. An error fails the call.
	StampQueryIdentity(ctx context.Context) (context.Context, error)
	// Lower rewrites prog, compiled against entityType, as a page filter:
	// Props, Traversals and Where of a [visibility.PageQuery], whose
	// predicates name every entity field prog reads and whose traversals
	// the page reader gates for the caller. The filter is the AND of the
	// three. An error means the filter does not lower exactly; its text
	// names the part that does not.
	Lower(ctx context.Context, prog *predicate.Program, entityType string) (
		filter visibility.PageQuery, err error)
}

// GraphCounter is the structural half of [GraphReader]: type-level tallies
// that name no individual row. Kept as its own interface so a wiring site can
// compose a gated row-reader with a raw counter without either pretending to
// be the other.
type GraphCounter interface {
	CountEntities(ctx context.Context, q store.EntityQuery) (int, error)
	CountRelations(ctx context.Context, q store.RelationQuery) (int, error)
}

// EntityWriter is the write capability MCP requires — the exact set its tool
// handlers call, declared here at the CALL SITE for the same reason
// [GraphReader] is: `entitymanager`'s own interface was a nine-method
// producer-side type that MCP has no business holding in full (TKT-IVSJV6).
// The wiring site supplies the project's *entitymanager.Manager, which
// satisfies this structurally.
//
// Three of the nine are absent because no MCP tool invokes them:
// UpdateEntity (the entity tool patches — it names the properties it touched
// rather than holding the whole record, TKT-80EWGM), ValidateCreate (an
// advisory dry-run the data-entry form path uses), and UpdateRelation.
//
// Every method here still routes through the manager, so ACL, audit and
// automations apply exactly as they do on any other write path — narrowing
// the interface removes methods, never gates.
type EntityWriter interface {
	CreateEntity(ctx context.Context, e *entity.Entity, opts entity.CreateOptions) (*entity.CreateResult, error)
	PatchEntity(ctx context.Context, id string, p entity.Patch) (*entity.UpdateResult, error)
	DeleteEntity(ctx context.Context, id string, cascade bool) (*entity.DeleteResult, error)
	DeleteEntityFace(ctx context.Context, id string, face entity.Face, cascade bool) (*entity.DeleteResult, error)
	RenameEntity(
		ctx context.Context, oldID, newID string, opts entity.RenameOptions,
	) (*entity.RenameResult, error)
	CreateRelation(
		ctx context.Context, key entity.RelationKey, opts entity.RelationOptions,
	) (*entity.Relation, error)
	DeleteRelation(ctx context.Context, key entity.RelationKey) error
}

// validate rejects a Deps missing any field whose zero value would
// defer a failure to request time — a nil collaborator panics inside a
// tool handler. Catching these at construction keeps the failure where it
// can be diagnosed. The Lua checks are in validateFor, because only a
// server built [WithLuaTools] uses Lua.
//
// Lua.Cache is intentionally absent: a nil cache is a valid "no cache"
// signal that lua.WithCache tolerates.
func (d Deps) validate() error {
	switch {
	case d.Reads.Store == nil:
		return errors.New("mcp: Deps.Reads.Store is required")
	case d.Meta == nil:
		return errors.New("mcp: Deps.Meta is required")
	case d.Reads.Tracer == nil:
		return errors.New("mcp: Deps.Reads.Tracer is required")
	case d.Reads.Searcher == nil:
		return errors.New("mcp: Deps.Reads.Searcher is required")
	case d.Reads.Validator == nil:
		return errors.New("mcp: Deps.Reads.Validator is required")
	case d.Writes.EntityManager == nil:
		return errors.New("mcp: Deps.Writes.EntityManager is required")
	case d.Config == nil:
		return errors.New("mcp: Deps.Config is required")
	case d.Watcher == nil:
		return errors.New("mcp: Deps.Watcher is required")
	case d.Watch.Changes == nil:
		return errors.New("mcp: Deps.Watch.Changes is required")
	case d.Watch.Rebind == nil:
		return errors.New("mcp: Deps.Watch.Rebind is required")
	case !d.Reads.World.IsSet():
		return errors.New("mcp: Deps.Reads.World is required (worlds.Compiled.DefaultWorld)")
	case !d.Reads.Families.IsSet():
		return errors.New("mcp: Deps.Reads.Families is required (worlds.Compiled.Families)")
	}
	if err := d.Channels.validate(); err != nil {
		return err
	}
	return d.Attachments.validate()
}

// validateFor is Deps.validate plus the checks that depend on how s was
// built: a server [WithLuaTools] needs the Lua write deps, and a server whose
// channel tools are registered needs the channel service. A free function to
// keep Server under its plimsoll load line.
func validateFor(s *Server, d Deps) error {
	if err := d.validate(); err != nil {
		return err
	}
	if s.luaTools && d.Lua.WriteDeps.EntityManager == nil {
		return errors.New("mcp: WithLuaTools requires Deps.Lua.WriteDeps")
	}
	// An empty root would make lua_run's script listing silently walk the
	// process CWD instead of the project's scripts/ dir.
	if s.luaTools && d.Lua.ProjectRoot == "" {
		return errors.New("mcp: WithLuaTools requires Deps.Lua.ProjectRoot")
	}
	if s.channelTools && d.Channels.Reader == nil {
		return errors.New("mcp: the channel tools are registered, so Deps.Channels is required")
	}
	return nil
}

// Watcher is the narrow file-watching capability MCP requires from
// its wiring site. Start arms the watcher with an opaque "something
// changed" callback; Pause / Resume temporarily suppress callbacks
// while in-process writes happen (e.g. entity rename). The wiring
// site supplies an adapter that translates these calls into the
// underlying filesystem watcher.
type Watcher interface {
	Start(onChange func()) error
	Stop()
	Pause()
	Resume()
}

// Server wraps the MCP server with rela-specific state.
//
// TODO(TKT-N0IKN9): Server started this arc over the 40-method load line;
// it is under it now (25 methods). The directive stays pinned to the actual
// count so extraction gains cannot silently erode; ratchet it further as
// the remaining handler clusters move out.
//
// 48 → 49: [Server.HTTPHandler] (TKT-BDG8U9). It belongs on Server — it
// exposes THIS server over a second transport, the peer of [Server.Serve] —
// and it is the only method the remote endpoint added: the stateless-transport
// choice lives inside it, and the wiring site holds an http.Handler rather
// than reaching for the SDK.
//
// 49 → 38 (TKT-YUETL7): the type-name helpers moved to typeResolver (they
// need only the metamodel) and the trace/export tool handlers moved to
// traceHandler / exportHandler (store + tracer, and store + resolver,
// respectively). Each is a field below, wired from Deps in [NewServer];
// registerTools points the affected AddTool lines at the field's methods.
//
// 38 → 25 (TKT-MGNE5L): the lua tools moved to luaHandler (the sole user of
// Lua deps / ProjectRoot), the schema tools + resource reads
// to schemaResourceHandler (store + metamodel), and the prompt handlers to
// promptHandler (store + metamodel + tracer + resolver). register* stay on
// Server and point at the fields' methods. The remaining handlers genuinely
// span deps — the next TKT-N0IKN9 slice.
//
// 25 → 27 (TKT-NU247U): [Server.ReloadDeps] and the unexported deps accessor.
// Both are the reload seam itself — ReloadDeps is the capability, and deps()
// is what makes every handler read the CURRENT snapshot instead of one baked
// in at construction. The six handler-group accessors that would also have
// landed here are free functions ([group], [setDeps], [bind]) precisely to
// keep this number from moving further; ratchet it back down with the
// remaining handler clusters.
//
//plimsoll:max-methods=27
type Server struct {
	mcp       *mcpgo.Server
	logger    *slog.Logger
	principal principal.Principal
	// assertedBy is the OS user behind a `--run-as` principal; see
	// [WithAssertedBy].
	assertedBy string
	// writeMode is the mode every call runs in; see [WithWriteMode].
	writeMode writemode.Mode
	// kept is the changeset of a server for one client; see
	// [WithKeptChangeset]. Nil: a call without a changeset starts a new one.
	kept *keptSession

	// luaTools registers lua_eval / lua_run. Off unless the wiring
	// asks for it with [WithLuaTools]; see that option for why.
	luaTools bool

	// tools limits which tools register; see [WithToolFilter]. Nil
	// registers every tool.
	tools *toolFilter

	// channelTools records that the channel tools are registered: realtime
	// was on when [NewServer] ran. A reload must then keep Deps.Channels.
	channelTools bool

	// pileReader and pileWriter back the pile tools, registered only when
	// both are set ([WithPiles]). pilesSet records that WithPiles was used,
	// so NewServer can refuse a half-wired capability.
	pileReader PileReader
	pileWriter PileWriter
	pilesSet   bool
	// flows backs the flow tools, registered only when set ([WithFlows]).
	flows FlowSteps
	// watch serves the watch tool; built in registerTools.
	watch *watchHandler

	// state publishes the reloadable (Deps, handlerSet) pair. Read it per
	// request via [Server.deps] / the s.<group>() accessors, never by
	// caching the result across a call — a schema hot-reload (TKT-NU247U)
	// swaps the whole snapshot between requests.
	//
	// Handler groups are NOT embedded fields any more. They used to be, and
	// registerTools passed method values like `group(s, selTrace).handleTraceFrom`
	// straight to AddTool — which binds the group BY VALUE at registration
	// time, so a reloaded snapshot would never reach an already-registered
	// tool. Registration now goes through closures that resolve the current
	// snapshot per call; see registerTools.
	state snapshotProvider
}

// setDeps derives and publishes the snapshot for d. Used by [NewServer], by
// [Server.ReloadDeps], and by test helpers building a Server literal — one
// call, so the deps and their handler groups cannot be set inconsistently.
//
// A free function rather than a method to keep Server under its plimsoll load
// line; it is package-internal wiring, not part of the type's surface.
func setDeps(s *Server, d Deps) { s.state.publish(newSnapshot(d)) }

// deps returns the currently published dependency bundle.
func (s *Server) deps() Deps { return s.state.current().deps }

// ReloadDeps atomically republishes the server against a freshly built
// dependency bundle, so subsequent requests observe the new metamodel and the
// services derived from it.
//
// This is how `rela mcp` picks up a `schema.yaml` edit without a restart
// (TKT-NU247U): the wiring site rebuilds the metamodel-derived service stack
// against the SAME store and searcher, then hands the new Deps here. The
// registered tool/resource/prompt SET is unchanged — only what the handlers
// read through — so no capability renegotiation is involved.
//
// An invalid bundle is refused and the previous one stays published: a reload
// driven by a file watcher must never be able to leave a running server
// without a usable metamodel.
//
// Safe to call while requests are in flight. A request that has already
// resolved the snapshot completes against it; the next one sees the new
// bundle.
func (s *Server) ReloadDeps(d Deps) error {
	if err := validateFor(s, d); err != nil {
		return err
	}
	setDeps(s, d)
	return nil
}

// group resolves one handler group out of the CURRENT snapshot. Callers pass a
// selector over [handlerSet]; see [bind] for why the resolution has to happen
// per request rather than once at registration.
//
// A free function rather than six accessor methods on Server: Server sits near
// its plimsoll load line, and six one-line getters would spend that budget on
// indirection rather than on capability.
func group[G any](s *Server, sel func(handlerSet) G) G {
	return sel(s.state.current().handlers)
}

// Selectors for the handler groups, used with [group] and [bind].
func selTypes(h handlerSet) typeResolver              { return h.types }
func selTrace(h handlerSet) traceHandler              { return h.trace }
func selLua(h handlerSet) luaHandler                  { return h.lua }
func selSchemaRes(h handlerSet) schemaResourceHandler { return h.schemaRes }
func selPrompts(h handlerSet) promptHandler           { return h.prompts }

// handlerSet is the extracted handler groups a [Server] carries.
//
// Grouping them in one struct is load-bearing, not cosmetic: every
// construction site wires them with a SINGLE whole-struct assignment
// (s.handlerSet = deps.handlers()), so a partially-wired Server cannot be
// built. Adding a seventh group adds a field here and every site picks it
// up — with per-field assignment, a site that forgot one would compile and
// then nil-panic at request time, which is how this was structured before
// and what the grouping exists to prevent. Keep it one value; do not
// spread these back out into separate returns.
type handlerSet struct {
	types     typeResolver
	trace     traceHandler
	lua       luaHandler
	schemaRes schemaResourceHandler
	prompts   promptHandler
	attach    attachmentHandler
	comments  commentHandler
	actions   actionHandler
	convs     conversionHandler
	leases    leaseHandler
	records   recordHandler
	channels  channelHandler
}

// handlers builds the extracted handler groups a [Server] carries. One
// derivation shared by [NewServer] and the test helpers that construct
// Server literals, so the wiring cannot drift between them.
func (d Deps) handlers() handlerSet {
	types := typeResolver{meta: d.Meta}
	return handlerSet{
		types:     types,
		trace:     traceHandler{store: d.Reads.Store, tracer: d.Reads.Tracer, meta: d.Meta},
		lua:       luaHandler{writeDeps: d.Lua.WriteDeps, cache: d.Lua.Cache, projectRoot: d.Lua.ProjectRoot},
		schemaRes: schemaResourceHandler{store: d.Reads.Store, meta: d.Meta, world: d.Reads.World},
		prompts: promptHandler{
			store: d.Reads.Store, meta: d.Meta, tracer: d.Reads.Tracer, types: types, world: d.Reads.World,
		},
		attach:   attachmentHandler{store: d.Reads.Store, deps: d.Attachments},
		comments: commentHandler{reader: d.Comments.Reader, adder: d.Comments.Adder, writer: d.Comments.Writer},
		actions:  actionHandler{runner: d.Commands.Actions},
		convs: conversionHandler{
			conv: d.Commands.Conversions, store: d.Reads.Store, watcher: d.Watcher, meta: d.Meta,
		},
		leases:  leaseHandler{svc: d.Leases},
		records: recordHandler{svc: d.Records},
		channels: channelHandler{
			reader: d.Channels.Reader, sessions: d.Channels.Sessions, writer: d.Channels.Writer,
			creator: d.Channels.Creator, inbox: d.Channels.Inbox, marker: d.Channels.Marker, files: d.Channels.Files,
			uploads:       d.Attachments.Uploads,
			refuseSignals: d.Channels.RefuseSignals, localIdentity: d.Channels.LocalIdentity,
			bindIdentity: d.Channels.BindIdentity,
		},
	}
}

// Option configures a [Server] at construction.
type Option func(*Server)

// WithPrincipal stamps p onto every tool-handler ctx via a server
// middleware so downstream audit records are correctly attributed.
// Applies to every registered tool — including lua_eval / lua_run /
// any future write tool — because the middleware runs ahead of all
// handlers (registration-time wrapping, not per-handler opt-in).
func WithPrincipal(p principal.Principal) Option {
	return func(s *Server) { s.principal = p }
}

// WithAssertedBy records the OS user who asserted the server's principal
// with `--run-as`. The fallback stamp in principalMiddleware then carries
// it to the graph audit (see [audit.WithAssertedBy]). Only stdio passes it;
// a principal that came with the request is not self-asserted.
func WithAssertedBy(user string) Option {
	return func(s *Server) { s.assertedBy = user }
}

// WithWriteMode runs every call of the server in mode m. The stdio command
// passes it for `rela mcp --propose`. It only tightens: a caller whose client
// baseline proposes stays in that mode.
func WithWriteMode(m writemode.Mode) Option {
	return func(s *Server) { s.writeMode = m }
}

// WithLuaTools registers the Lua scripting tools (lua_eval,
// lua_run). Only the stdio wiring passes it.
//
// Opt-in because a script is caller-supplied code that runs in the server
// process. Over stdio the caller already controls the machine. Over HTTP it
// would let any remote caller run arbitrary scripts, which is a
// denial-of-service surface the remote API does not need. Making the default
// "absent" means a new networked wiring cannot expose them by forgetting to
// opt out.
func WithLuaTools() Option {
	return func(s *Server) { s.luaTools = true }
}

// principalMiddleware stamps the server's Principal on every inbound
// request ctx. Registered once in NewServer via AddReceivingMiddleware
// so no per-handler opt-in is required (AGENTS.md: "make the wrong thing
// impossible to write" — a new write tool added to the server inherits
// the stamp automatically).
//
// The go-sdk's middleware is method-level rather than tool-level, so
// unlike the previous ToolHandlerMiddleware this also covers resource
// and prompt handlers. That is a strict improvement: those surfaces
// read the graph too (see RR-CFFL52 / RR-NSUN49) and previously ran
// with no principal on the ctx at all.
//
// **An identity already on the ctx WINS.** Under stdio there is never
// one, so this is the stdio server's own principal in practice. Over
// HTTP (TKT-BDG8U9) the transport hands the SDK the *http.Request ctx,
// which the middleware chain has already stamped with the JWT-verified
// caller — and overwriting that with a process-wide identity would
// attribute every remote caller's writes to one principal AND hand the
// ACL the wrong subject to gate reads against. The construction-time
// principal is the fallback for a transport that carries no identity,
// not an override of one that does.
//
// NewServer guarantees s.principal is non-zero, so the fallback is
// never the zero Principal.
func (s *Server) principalMiddleware(next mcpgo.MethodHandler) mcpgo.MethodHandler {
	return func(ctx context.Context, method string, req mcpgo.Request) (mcpgo.Result, error) {
		// Capture state once per call: the binder below and every handler
		// read this one snapshot.
		// A Server literal in a test may not have published one yet.
		snap := s.state.current()
		if snap != nil {
			ctx = withSnapshot(ctx, snap)
		}
		ctx = writemode.With(ctx, s.writeMode)
		if _, stamped := principal.Stamped(ctx); stamped {
			return next(ctx, method, req)
		}
		ctx = principal.With(ctx, s.principal)
		if s.assertedBy != "" {
			ctx = audit.WithAssertedBy(ctx, s.assertedBy)
		}
		if snap == nil {
			return next(ctx, method, req)
		}
		if bind := snap.deps.BindIdentity; bind != nil {
			bound, err := bind(ctx)
			if err != nil {
				// The resolve error can carry store or principal details, so
				// it is logged and the client gets a fixed message.
				s.logger.WarnContext(ctx, "mcp: could not resolve the caller's identity",
					"method", method, "err", err)
				return nil, errIdentityUnresolved
			}
			ctx = bound
		}
		return next(ctx, method, req)
	}
}

// errIdentityUnresolved is the fixed error a call gets when the server could
// not resolve its identity. The cause is logged, not returned.
var errIdentityUnresolved = errors.New("mcp: could not resolve the caller's identity")

// NewServer creates a new MCP server for a rela project. Returns an
// error if [WithPrincipal] was not supplied — silently degrading to
// `unknown/unknown` audit attribution would be an invisible
// production bug (AGENTS.md "constructors reject nil required
// fields"). Tests must pass a non-zero Principal too — use any
// non-empty `principal.Principal{User: ..., Tool: ...}`.
func NewServer(deps Deps, version string, opts ...Option) (*Server, error) {
	s := &Server{
		logger: slog.Default().With("component", "mcp"),
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.principal.IsZero() {
		return nil, errors.New("mcp.NewServer: Principal is required (use WithPrincipal)")
	}
	if err := validateFor(s, deps); err != nil {
		return nil, err
	}
	if s.pilesSet && (s.pileReader == nil || s.pileWriter == nil) {
		return nil, errors.New("mcp.NewServer: WithPiles requires both a PileReader and a PileWriter")
	}
	setDeps(s, deps)
	s.channelTools = deps.Channels.Reader != nil && deps.Channels.Reader.Enabled()

	// Capabilities are inferred by the go-sdk from the features actually
	// registered below (tools/resources/prompts each gain listChanged when
	// the first one is added), so there is no explicit With*Capabilities
	// equivalent to carry over.
	mcpServer := mcpgo.NewServer(
		&mcpgo.Implementation{Name: "rela", Version: version},
		&mcpgo.ServerOptions{
			Instructions: serverInstructions(deps.Meta, s.channelTools, deps.Writes.Proposals != nil),
		},
	)

	s.mcp = mcpServer
	s.mcp.AddReceivingMiddleware(s.principalMiddleware)

	s.registerTools()
	if err := s.tools.check(); err != nil {
		return nil, err
	}
	s.registerResources()
	s.registerPrompts()

	return s, nil
}

// noticeInstruction explains the NOTICE section of a write result, or is
// empty when no entity type declares a notice.
func noticeInstruction(meta *metamodel.Metamodel) string {
	for _, def := range meta.Entities {
		if def.Notice != "" {
			return "After the warnings, a write to a type with a notice carries `NOTICE:` " +
				"with the operator's note about the type; read it. "
		}
	}
	return ""
}

// serverInstructions builds the MCP instructions: what this graph holds and
// the conventions several tools share. The conventions live here, once,
// rather than in each tool description, because instructions are sent once
// per session and descriptions are sent per tool.
//
// The entity type list tells the agent what domain this server covers, so it
// can decide whether the tools are relevant at all without spending a call.
// It is built at construction: a schema hot-reload (TKT-NU247U) does not
// renegotiate the session, so a type added later appears in the schema tool
// but not here. With the channel tools registered, it adds the rule for
// their untrusted content, and with proposals what `PROPOSED` means.
func serverInstructions(meta *metamodel.Metamodel, channels, proposals bool) string {
	types := meta.EntityTypes()
	natsort.Strings(types)
	var b strings.Builder
	b.WriteString("rela graph of typed entities and relations, defined by a schema. ")
	if len(types) > 0 {
		b.WriteString("Entity types: ")
		b.WriteString(strings.Join(types, ", "))
		b.WriteString(". ")
	}
	b.WriteString("Call schema (optionally with a type) before creating entities or filtering. " +
		"Entity summaries carry a title resolved from the type's display property. " +
		"Entities carry a `url` to their page in the web app when the server knows its address; " +
		"use it when you link an entity for the user. " +
		"Write results start with `WARNINGS (n):` when soft validation failed; the write still succeeded. " +
		noticeInstruction(meta) +
		"In update_entity, a null property value removes the property; an empty string is ignored. " +
		"To wait for changes instead of polling, use watch.")
	if channels {
		b.WriteString(channelInstruction)
	}
	if proposals {
		b.WriteString(proposalInstruction)
	}
	return b.String()
}

// HTTPHandler returns an http.Handler serving this server over Streamable
// HTTP, for mounting inside an existing router (TKT-BDG8U9). The caller owns
// authentication, ACL and routing; this method owns only the MCP transport.
//
// **Stateless is required, not a tuning choice.** Protocol revision
// 2026-07-28 is reachable ONLY on a stateless server in the go-sdk — a
// session-bearing one negotiates down to 2025-11-25, because the newer
// revision removes sessions entirely. Consequences the caller inherits:
//
//   - GET and DELETE get 405; only POST carries messages.
//   - Server→client requests are rejected (there is no channel to answer on).
//   - Notifications reach the client only within an in-flight request.
//
// That last point is why the file watcher is pointless on this transport and
// a caller should pass a no-op [Watcher]: `resources/list_changed` has no
// stateless equivalent. Remote clients re-read on demand and see fresh data,
// because every read goes to the store.
//
// The returned handler serves THIS server for every request, so per-request
// state must travel on the ctx rather than be baked in here. That is exactly
// how identity works: the transport passes the *http.Request ctx through to
// handlers, and Server.principalMiddleware preserves a principal already
// stamped there in preference to the construction-time one.
//
// Each request's origin rides on its ctx, so entity results carry a `url`
// into the web app on this transport (see [entityURL]).
//
// The request body limit is raised from the go-sdk's 4 MiB default to fit an
// attach_file call at [MaxUploadBytes]; see maxRequestBodyBytes.
//
// The go-sdk's DNS-rebinding guard is disabled. It rejects any non-loopback
// Host on a connection accepted over loopback, which is every request in
// production: rela-server binds 0.0.0.0 and the proxy in front of it connects
// over 127.0.0.1, forwarding the public Host. The guard protects
// unauthenticated local servers. This endpoint is only mounted behind the
// verified-JWT gate (see httpapi.App.SetRemoteMCP), and a rebinding page
// cannot produce a signed assertion.
func (s *Server) HTTPHandler() http.Handler {
	h := mcpgo.NewStreamableHTTPHandler(
		func(*http.Request) *mcpgo.Server { return s.mcp },
		&mcpgo.StreamableHTTPOptions{
			Stateless:                  true,
			DisableLocalhostProtection: true,
			MaxRequestBodyBytes:        maxRequestBodyBytes,
		},
	)
	return newLargeRequestGate(largeRequestSlots).wrap(withRequestBaseURL(h))
}

// Serve starts the MCP server on stdio and blocks until the peer
// disconnects or ctx is cancelled.
func (s *Server) Serve(ctx context.Context) error {
	// coverage-ignore-start: main-or-wiring: Serve() is the process-level stdio entry point — it arms the real
	// filesystem watcher and blocks in
	// server.ServeStdio reading os.Stdin/writing os.Stdout, unreachable by a unit test.
	s.logger.Info("starting rela MCP server on stdio")

	// Start the file watcher; MCP only cares "something changed."
	//
	// Behavior change vs mark3labs (TKT-UIR41P, documented delta): the
	// previous library exposed SendNotificationToAllClients, which this
	// callback used to push notifications/resources/list_changed on every
	// file change. The go-sdk has no equivalent — it emits list_changed
	// automatically when the resource SET changes (AddResource /
	// RemoveResources), which is a different event from "the contents
	// behind a resource template changed", and offers no exported way to
	// send an ad-hoc one.
	//
	// Resources here are a static list plus two URI templates, so the set
	// never changes at runtime; only contents do. Rather than fake a
	// set-change to trigger the notification, the callback now just logs.
	// Clients re-read on demand and see fresh data, because every read
	// goes to the store. The practical loss is that a client caching a
	// resource list is not proactively invalidated — acceptable, and
	// aligned with the direction of the 2026-07-28 spec, which requires an
	// explicit subscriptions/listen opt-in for these notifications anyway.
	if err := s.deps().Watcher.Start(func() {
		s.logger.Info("graph re-synced from file changes")
	}); err != nil {
		s.logger.Warn("file watcher not started", "error", err)
	}

	defer s.deps().Watcher.Stop()

	return s.mcp.Run(ctx, stdioTransport())
	// coverage-ignore-end
}
