package httpapi

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net/http"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/attachment"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/caldavalias"
	"github.com/Sourcehaven-BV/rela/internal/changefeed"
	"github.com/Sourcehaven-BV/rela/internal/cmdexec"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/git"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/mailbrand"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/migration"
	"github.com/Sourcehaven-BV/rela/internal/openapi"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/relresolve"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/state"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/templating"
	"github.com/Sourcehaven-BV/rela/internal/tracer"
	"github.com/Sourcehaven-BV/rela/internal/validator"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// ConfigFile is the conventional filename for data-entry configuration within a rela project.
const ConfigFile = dataentryconfig.ConfigFile

// userDefaultsFile is the filename for user-specific default values within the .rela directory.
const userDefaultsFile = "user-defaults.yaml"

// userPaletteFile is the filename for user-specific palette overrides within the .rela directory.
const userPaletteFile = dataentryconfig.UserPaletteKey

// entityRecreator is the create-only write a history restore of a deleted
// face needs. It never falls through to an update: a face recreated between
// the restore's resolve and its write surfaces as ErrEntityAlreadyExists, not
// as a whole-record overwrite of the live row (see entitymanager.RecreateEntity).
type entityRecreator interface {
	RecreateEntity(ctx context.Context, e *entity.Entity) (*entity.UpdateResult, error)
}

// appEntityWriter is the write surface App itself calls — the CalDAV write
// path, entity/relation history restore, and the value it hands to the Lua
// writer runtime. See the internal/entitymanager package doc for the
// consumer-side rule this follows (TKT-IVSJV6).
//
// Exactly the seven methods App invokes. RenameEntity and ValidateCreate are
// absent: the SPA has no rename affordance (renames are a CLI and MCP
// operation), and the form's dry-run preview lives on writeHandler, which
// declares its own narrower entityMutator.
//
// This stays minimal because NewApp takes the CONCRETE *entitymanager.Manager
// and passes that to the sub-handler constructors, rather than distributing
// this narrowed value. Otherwise App would have to hold the union of its own
// calls and every child's — ValidateCreate for writeHandler, and so on — which
// is the "wide because it is a distributor" problem this ticket removed one
// level up. A composition root taking the concrete type is the right shape;
// each handler narrows at its own field.
type appEntityWriter interface {
	CreateEntity(ctx context.Context, e *entity.Entity, opts entity.CreateOptions) (*entity.CreateResult, error)
	UpdateEntity(ctx context.Context, e *entity.Entity) (*entity.UpdateResult, error)
	PatchEntity(ctx context.Context, id string, p entity.Patch) (*entity.UpdateResult, error)
	DeleteEntity(ctx context.Context, id string, cascade bool) (*entity.DeleteResult, error)
	CreateRelation(
		ctx context.Context, key entity.RelationKey, opts entity.RelationOptions,
	) (*entity.Relation, error)
	UpdateRelation(
		ctx context.Context, key entity.RelationKey, opts entity.RelationOptions,
	) (*entity.Relation, error)
	DeleteRelation(ctx context.Context, key entity.RelationKey) error
	// ReplaceRelations is how CalDAV moves a to-do between the collections
	// of a single-valued membership relation (TKT-65LVAK).
	ReplaceRelations(
		ctx context.Context, creates []entitymanager.RelationCreate, removes []entity.RelationKey,
	) ([]*entity.Relation, error)
	// DeleteEntityFace is here for the script runtime's Mutator, which App
	// hands a.entityManager as.
	DeleteEntityFace(ctx context.Context, id string, face entity.Face, cascade bool) (*entity.DeleteResult, error)
}

// App is the central application struct for the data-entry server.
//
// # Concurrency model
//
// The co-derived reload core (config, metamodel, style map, OpenAPI
// generator) lives in an immutable [Schema] published via [schemaProvider]'s
// atomic.Pointer. Handlers call a.State() once at entry and work against a
// coherent snapshot for the duration of the request — no lock acquisition, no
// risk of observing a half-reloaded world. Independently-owned reloadable
// state (logo, palette, user defaults) lives in its own self-synchronized
// service, not the snapshot.
//
// Reloads (triggered by the file watcher via reloadConfig) derive a new Schema
// and publish it atomically via a.schema.Reload. The previous snapshot is
// garbage-collected once no reader holds it.
//
// Mutations run concurrently; there is no App-level write lock
// (TKT-WE0S2K). Readers go through a.State(). reloadMu serializes the
// reload itself.
//
// # What App owns
//
// App is the composition of the server: it holds the collaborators, wires the
// handlers and publishes the reloadable snapshot. Most route families have a
// handler type of their own. The per-request identity and origin checks are
// on the embedded requestGuard.
type App struct {
	// Primitives — immutable after NewApp.
	fs    storage.FS
	paths *project.Context

	// Core services. Some are passed in (store, entityManager,
	// searcher); the rest are constructed from primitives inside
	// NewApp.
	store store.Store
	// versions is the content-versioning service (entity + relation history
	// reads), a pgstore-only injected concern — nil on fs/mem builds, where the
	// history endpoints return 501. The history handlers bind the narrow
	// sub-interface they need rather than type-asserting the store.
	versions      store.VersionService
	entityManager appEntityWriter
	// gated is entityManager behind the caller's field and relation rules
	// ([entitymanager.FieldGated]), for the writes whose handler does not
	// check them itself: CalDAV and accepted suggestions.
	gated *entitymanager.Manager

	// versionTags backs the version tag bindings (TKT-VO6VG9): writer writes
	// through the entitymanager and reaches action scripts only; reader
	// resolves a tag for rela.version_by_tag. Both nil until
	// [SetVersionTags], which leaves scripts without tags.
	versionTags versionTagWiring

	// oauth backs rela.oauth in action scripts (TKT-01KZSO). Nil until
	// [SetOAuthTokens]; rela.oauth then reports not_configured.
	oauth lua.OAuthTokens

	// luaHost is the host config and the Lua seams of the services the App
	// serves, set by [SetLuaHost]. Every script runtime the App builds
	// (actions, document renders, webhook scripts) carries them, so tenant
	// mode's withheld host config applies here as it does to automations.
	luaHost luaHostWiring

	// recreator brings a deleted face back at its own id on a history
	// restore, create-only (see entitymanager.RecreateEntity).
	recreator entityRecreator

	// caldavAliases links CalDAV resources to entities. Optional: nil when no
	// alias service is wired, in which case the CalDAV routes are not served
	// (a collection with no way to remember client-created resources would
	// duplicate every to-do on the next sync).
	caldavAliases *caldavalias.Service
	// worlds resolves a `?world=` name to its compiled scope. [NewApp]
	// requires it. Only a test App built without NewApp leaves it nil, and
	// that App serves the generated default world only — see world.go.
	worlds WorldLookup
	// copies serves the copy surface (list-by-source, invoke-by-name).
	// Constructed in NewApp from the entity manager, which is required, so
	// this is never nil — see copiesHandler's doc for why a nil-and-skip
	// design would render a wiring bug as a valid domain answer.
	copies      *copiesHandler
	conversions *conversionHandler
	taskItems   *taskItemConversionHandler
	// worldNeighbors resolves an entity's LINKS under the request's world
	// (TKT-WRLDAPI item 4). Nil until [SetWorldNeighbors] is called, in
	// which case a world-bound response carries no relations — the pre-item-4
	// behavior, which is safe but is the gap RULING 12 closed. Separate from
	// `worlds` because the two are injected from different places: the world
	// LOOKUP is a compiled map, this is a store-backed capability.
	worldNeighbors *worldNeighbors
	// faceEdges is the one gated read of a served face's edges, bound to
	// worldNeighbors. Every single-entity response reads its edges through
	// it. See [faceEdgeReader].
	faceEdges faceEdgeReader
	// comments owns the commentary routes (TKT-FIO205). Always non-nil; the
	// SERVICE inside it is nil when the metamodel declares no enabled
	// `comments:` block, which is the "feature absent" signal — the routes 404
	// and no storage is touched.
	comments *commentsHandler
	// piles owns the piles routes (TKT-K3RJLH). Always non-nil; the service
	// inside is nil until SetPiles, which is the "feature absent" signal.
	piles *pilesHandler
	// leases owns the lease routes and `_lease` (TKT-4YPG4Q). Nil until
	// [SetLeases], which is the "feature absent" signal; its methods accept
	// a nil receiver.
	leases *leasesHandler
	// listOrder stores each user's manual list order (TKT-AVNEX5T). Nil
	// until [SetListOrder], which is the "feature absent" signal.
	listOrder listOrderStore
	// records owns the record routes (TKT-J7Q9C4K). Nil until [SetRecords],
	// which is the "feature absent" signal; its methods accept a nil
	// receiver.
	records *recordsHandler
	// changesets owns the proposer's changeset routes (TKT-45J3MAF). Nil
	// until [SetChangesets], which is the "feature absent" signal; its
	// methods accept a nil receiver.
	changesets     *changesetsHandler
	closeChangeset changesetCloser
	// auditRead owns the audit routes (TKT-X1ZFO04). Nil until
	// [SetAuditLog], which is the "feature absent" signal.
	auditRead *auditHandler
	// channels owns the channel routes (TKT-ZU7P13). Nil until
	// [SetChannels], which is the "feature absent" signal; its methods
	// accept a nil receiver.
	channels *channelsHandler
	searcher search.Searcher
	// visibleSearcher is the ACL-scoped search seam (TKT-BA8BSX):
	// executeQuery routes free-text searches through it so /_search
	// and the _position search scope only ever see hits the request
	// principal may read. Per-backend wiring: search.NewVisible over
	// the regular searcher on fs/memory builds, pgstore-native on the
	// postgres build.
	visibleSearcher search.VisibleSearcher
	// nextActions owns /_next_action, its per-user state and its condition
	// compiler. Always non-nil after NewApp; see [App.SetNextActions].
	nextActions *nextActionHandler

	// viewConditions resolves a list's or kanban's compiled `condition:`.
	// Injected for the same reason the next-action condition compiler is: the
	// compiler lives above this package, and arch-lint forbids httpapi importing
	// conditionlint or predicate.
	//
	// A missing program fails a list or kanban with 500. A traverse step
	// returns 422 without a lookup or when a collected type needs a
	// missing program.
	viewConditions ViewConditionFunc
	// assignExprs evaluates `assign:` value expressions (TKT-FGE5G3I).
	assignExprs AssignExprFunc

	// queryScopes compiles `query_scopes:`; see SetQueryScopeResolver.
	queryScopes QueryScopeResolverFunc

	// visibleReader is the ACL-bounded entity-read seam (TKT-N26KLB): the
	// entity-read analog of visibleSearcher. Read handlers gate single-GET
	// and include-filtering through it so the read gate is applied
	// structurally rather than by per-call-site convention. Wraps the same
	// `store` handle; the gate is resolved per-request from the context.
	visibleReader visibleReader
	// reader is the ungated entity/relation read seam over the store. Extracted
	// from App (TKT-N26KLB); a single-dep leaf shared by read/write/affordance
	// paths. ACL scoping lives in visibleReader, not here.
	reader entityReader
	// viewReader is the row-gating + field-redacting read-out seam
	// (visibility.PolicyReader, DEC-ZBI39P) for the view pipeline. executeView
	// loads raw from the store during traversal (a where: filter may reference
	// a hidden property, and edges are walked by id), then routes the assembled
	// result through viewReader so section builders receive already-redacted
	// entities — closing BUG-9QL9XV (property values) and BUG-R9EHKV (titles,
	// via Redact's _title fallback) structurally rather than per-field in
	// sections.go. Same wiring as the export handler's visReader.
	viewReader visibility.Reader
	tracer     tracer.Tracer
	validator  validator.Validator
	// ruleChecker is the same validator, for the copy guard's one-entity
	// checks (see [copyRuleChecker]).
	ruleChecker entityRuleChecker
	// analyzeAPI owns /_analyze and the analysis service behind it.
	// Always non-nil after NewApp.
	analyzeAPI *analyzeHandler
	// lists is the shared list read pipeline (list, nav, dashboard, export,
	// gantt, next-action and /_position). Always non-nil after NewApp.
	lists *listPipeline
	// entities owns the v1 entity read surface, /_search and /_position.
	// Always non-nil after NewApp.
	entities *entityReadHandler
	// affordances computes the _actions/field/relation affordance maps and runs
	// write-time affordance validation. Extracted from App (TKT-N26KLB M5.2);
	// shares the same acl.ACL as the write path (contract-test invariant).
	affordances affordanceService
	// serializer renders an entity into its v1.Entity wire shape. Extracted from
	// App (TKT-N26KLB); pure transform — handlers pass the entity's already-
	// loaded outgoing relations, the serializer does no loading.
	serializer entitySerializer
	// logo owns the user-uploaded sidebar logo — persistence AND the served
	// in-memory cache — self-synchronized. Extracted from the schema snapshot so the
	// logo no longer rides the App-wide snapshot.
	logo *logoStore
	// palette owns the user palette override and the resolved palette (derived
	// from Cfg.Palette + the override). Self-synchronized; extracted from
	// Schema. The reload/save paths hand it the current Cfg.Palette so it can
	// recompute — see paletteService.Reresolve.
	palette *paletteService
	// settings owns the per-user default values (create-form/relation defaults).
	// Self-synchronized; extracted from the schema snapshot.
	settings *settingsService
	// commands owns the user-configured command surface (SSE shell-exec,
	// file/URL launchers, command resolution). Extracted from App (TKT-R68TV8);
	// holds narrow closures over the schema snapshot, Services bundle, project
	// root, and the view executor.
	commands *commandHandler
	// attachments owns the entity-attachment routes (upload/download/detach).
	// Extracted from App (TKT-R68TV8); closures over the swappable acl/audit/
	// field-resolver collaborators.
	attachments *attachmentHandler
	// export owns the view-export routes (transform list, entity/list export).
	// Extracted from App (TKT-JF5JI8).
	export *exportHandler

	// write owns the entity/relation CRUD + clone + conflict-resolve write
	// nucleus (TKT-R68TV8 M5.4).
	write *writeHandler
	// batch owns POST /api/v1/_batch, the atomic multi-create (TKT-BO8CYG9).
	batch *batchHandler
	// flows owns /api/v1/_flows (TKT-ZAXRXND); nil until SetFlows, and the
	// routes then answer 404.
	flows *flowsHandler
	// remotes owns /api/v1/_remotes (TKT-0FMYPEZ); nil until SetRemotes,
	// and the routes then answer 404.
	remotes *remotesHandler
	// reconcile owns POST /api/v1/_reconcile (TKT-VP02WHG); nil until
	// SetReconcile, and the endpoint then answers 501.
	reconcile *reconcileHandler
	// views owns the read-only view-assembly surface: view traversal,
	// section building, and the /_views, /_sidepanel, /_sidebar endpoints
	// (TKT-R68TV8). This surface never mutates.
	views *viewsHandler
	// queries owns the search-query pipeline: executeQuery (shared by
	// /_search, the `_position` search scope and the next-action engine),
	// the list endpoint's `?q=` id-set helper, and the sort / property-filter
	// passes those share (TKT-SJ0LRS). Read-only.
	queries *queryService
	// gantt owns the read-only gantt tree endpoint (TKT-MW28U5). Like views,
	// it never mutates.
	gantt  *ganttHandler
	sankey *sankeyHandler
	// schemaAPI owns the configuration endpoints (/_schema, /_config, the
	// OpenAPI spec, /_templates) and the templater behind /_templates.
	// Always non-nil after NewApp.
	schemaAPI *schemaHandler
	// conflictsAPI owns the merge-conflict list and detail routes. Always
	// non-nil after NewApp.
	conflictsAPI *conflictsHandler
	cfgLoader    config.Loader
	// assets is cfgLoader seen as the custom/ and apps/ reader; NewApp
	// requires the loader to support it.
	assets ProjectAssets
	// editor is the <rela-editor> bundle NewRouter took from its UI.
	editor editorSlot
	kv     state.KV
	acl    acl.ACL

	// attachmentOwner is the manager's attachment surface: the one write
	// that may change a file value, and the lock serializing writers to one
	// entity's attachments for web uploads, remote MCP tools, the copy engine
	// and face deletes alike. The zero value (a manager without a file
	// property in its metamodel) fails every attachment write.
	attachmentOwner entitymanager.Attachments

	// attachmentUploads bounds concurrent uploads in this process, web and
	// remote MCP together.
	attachmentUploads *attachment.Limiter

	// attachmentRunner drives external scan/transform commands for uploads.
	// nil out-of-box → uploads get native MIME validation only (Phase 2 wires
	// the cmd: harness). See internal/attachment.PolicyProcessor.
	attachmentRunner attachment.CommandRunner

	// documents renders and caches documents. Created once in NewApp so
	// singleflight deduplication is stable across requests.
	documents *documentService

	// scriptEngine is the long-lived Lua script engine used for action
	// execution. Holding one per App (rather than per-request) means
	// every request shares the same rela.cache state, which is the
	// whole point of having a cache in a long-lived server.
	scriptEngine *script.Engine

	// schema publishes the current reloadable co-derived core (config,
	// metamodel, style map, OpenAPI generator). Readers: a.State(). Writers:
	// the watcher's reload path (reloadConfig → schema.Reload). Initial
	// snapshot is published in NewApp.
	schema schemaProvider

	// reloadMu serializes reloadConfig and reloadRealtime. schema.Reload
	// publishes by load-then-store, so two overlapping reloads could publish
	// the older file last, and each path checks one file against the other's
	// state. Readers never take it; they go through a.State().
	reloadMu sync.Mutex

	// gitOps provides git operations when git is enabled. Set once in
	// NewApp; never reloaded.
	gitOps *git.Ops

	// broker delivers SSE events to connected browsers for live-reload.
	broker *eventBroker

	// stopConfigWatch releases the app.yaml subscription. Set by
	// StartWatching; nil when watching is not active.
	stopConfigWatch func()

	// realtime reloads realtime.yaml; nil when realtime is not wired. Set
	// once by [SetRealtime] before StartWatching.
	realtime realtimeReloader
	// stopRealtimeWatch releases the realtime.yaml subscription, like
	// stopConfigWatch.
	stopRealtimeWatch func()

	// feed numbers store change events for SSE connections and lets them
	// resume (TKT-3A1200). Built in NewApp and never reassigned, so request
	// goroutines read it without a lock; StartWatching starts it and
	// StopWatching closes it.
	feed *changefeed.Bus

	// sse owns the live-reload event stream and the store-event bridge.
	// Always non-nil after NewApp.
	sse *sseHandler
	// gitAPI owns the git status and sync routes and the background fetch.
	// Always non-nil after NewApp.
	gitAPI *gitHandler
	// live holds the live-view subscriptions and their replay worker
	// (TKT-HJ5Z9Y). Built in NewApp; the worker runs between StartWatching
	// and StopWatching.
	live *liveHub

	// configure serves /api/v1/_configure; nil keeps the routes absent. Set
	// once by [SetConfigure] before NewRouter.
	configure http.Handler

	// reloadPaused, while above zero, makes an app.yaml change event a
	// no-op. See [PauseConfigReload].
	reloadPaused atomic.Int32

	requestGuard

	// mcpHandler, when non-nil, serves the remote MCP endpoint at
	// [MCPPath]. Built once by SetRemoteMCP (before NewRouter) from an
	// [MCPHandlerFactory]; nil means the route is not registered at
	// all, so an upgraded server serves no MCP until an operator opts
	// in. SetRemoteMCP refuses to enable it without jwtGate — see its
	// doc comment for why.
	//
	// It is a plain http.Handler because `internal/mcp` is the only
	// component allowed to import the MCP go-sdk (arch-lint).
	mcpHandler http.Handler

	// collab admits co-editing connections to the process-wide relay
	// (TKT-CJL604). Nil unless [EnableCollab] ran: the desktop and the CLI
	// serve no co-editing.
	collab *collabHandler

	// fieldResolver decides per-entity field, option, and
	// relation-meta affordances surfaced as `_fields` / `_relations`
	// on the wire and enforced on writes. Required (never nil) —
	// callers that don't want affordances pass NopFieldVerdictResolver{}.
	// The eventual predicate-engine ticket replaces the stub
	// implementations with a policy-driven resolver via the same
	// interface.
	fieldResolver FieldVerdictResolver

	// webhook holds the inbound-IdP webhook receiver (verifier + target action +
	// dedup). nil until SetWebhookReceiver is called, in which case the
	// /webhooks/idp route is not mounted. Optional wiring, like security and
	// principalResolver above.
	webhook *webhookReceiver

	// auditSink records short-circuit rejections (affordance gates)
	// that never reach the entitymanager. ACL denials already get a
	// `denied-write` row from the manager; affordance denials emit
	// the same op via this sink so log readers see a unified stream.
	// Required (never nil) — callers pass [audit.Nop] to opt out.
	auditSink audit.Audit
}

// StopWatching releases the app.yaml subscription started by
// [App.StartWatching] and stops the change feed for good; open SSE streams
// keep running without entity changes until the broker closes. The store
// watcher is not stopped here: the store owns it. An App cannot watch again
// afterwards. Call it from a single goroutine; concurrent Start/Stop is not
// supported.
func (a *App) StopWatching() {
	if a.stopConfigWatch != nil {
		a.stopConfigWatch()
		a.stopConfigWatch = nil
	}
	if a.stopRealtimeWatch != nil {
		a.stopRealtimeWatch()
		a.stopRealtimeWatch = nil
	}
	if a.live != nil {
		a.live.stop()
	}
	if a.commands != nil && a.commands.jobs != nil {
		a.commands.jobs.stop()
	}
	if a.feed != nil {
		a.feed.Close()
	}
}

// State returns the current reloadable [Schema] snapshot. Handlers should call
// State() once at entry and use the returned snapshot consistently
// throughout, instead of making multiple calls that could see different
// snapshots after a concurrent reload.
func (a *App) State() *Schema { return a.schema.Current() }

// Cfg returns the current data-entry config (convenience accessor).
// Equivalent to a.State().Cfg.
func (a *App) Cfg() *Config { return a.State().Cfg }

// Meta returns the current metamodel (convenience accessor).
func (a *App) Meta() *metamodel.Metamodel { return a.State().Meta }

// luaWriteDeps builds a lua.WriteDeps bundle from the current metamodel, per
// action-script invocation, so metamodel reloads reach scripts.
// Reads are ACL-bound to the request principal: a script sees exactly the
// caller's view. There is no raw read handle: update_entity patches through
// the manager, so a redacted read can never feed a write.
func (a *App) luaWriteDeps() lua.WriteDeps {
	redactor := appRedactor(a)
	return a.piles.scriptPiles(lua.WriteDeps{
		ReadDeps: lua.ReadDeps{
			VisibleReader: a.scriptReader(redactor),
			Tracer:        a.scriptTracer(redactor),
			Searcher:      a.searcher,
			Meta:          a.Meta(),
			ProjectRoot:   a.paths.Root,
			Files:         a.cfgLoader,
			Host:          a.luaHost.host,
			World:         defaultWorldScope(a.worlds),
			MailBranding:  mailbrand.Source{Config: a.cfgLoader, KV: a.kv},
			Seams:         a.luaHost.seams,
		},
		EntityManager:   a.entityManager,
		RefusalRecorder: refusalRecorder(a.auditSink),
	})
}

// appRedactor returns the field-redaction seam over the affordance service
// (visibility.FieldRedactor), closing over App.affordances via a closure so it
// stays valid after test builders rebind the service. It is the one source of
// the affRedactor used by the script reader, the export handler, and the view
// pipeline. A package function, to keep App small.
func appRedactor(a *App) visibility.FieldRedactor {
	return affRedactor{aff: func() affordanceService { return a.affordances }}
}

// scriptReader returns the ACL-bound read-out handle for script runtimes,
// or the raw store when no Declarative policy is configured (NopACL).
// When a policy is configured but the gate cannot be built, it fails closed
// with [visibility.DenyReader]: the unattended IdP webhook also uses this
// path, and a silent fallback to full-graph reads would be a disclosure.
// Unlike appbuild, a nil redactor is not replaced by NopRedactor: here it is a
// wiring bug, and swapping it would silently drop field-level redaction.
func (a *App) scriptReader(redactor visibility.FieldRedactor) lua.EntityReader {
	return gatedScriptReader(a.acl, a.store, scriptHistory{
		versions: a.versions, tags: a.versionTags.reader, schema: historySchema(a.Meta()),
	}, redactor, familiesOption(a), defaultWorldScope(a.worlds))
}

// familiesOption is the resolver option every App-wired resolver takes, so a
// Family lists faces in declaration order on every read tier (G18).
//
// A free function rather than an App method, to keep App small.
func familiesOption(a *App) visibility.ResolverOption {
	return visibility.WithFamilies((&appFamilies{app: a}).scope)
}

// appFamilies resolves the families scope from the LIVE App, so worlds set
// after construction are honored. NewApp sets app once it has built the App;
// before that faces sort by token.
type appFamilies struct{ app *App }

func (o *appFamilies) scope() store.WorldScope {
	if o.app == nil {
		return familiesScope(nil, nil)
	}
	return familiesScope(o.app.worlds, o.app.Meta())
}

// lateGatedReader is a lua.EntityReader that resolves the gated reader from the
// LIVE App on every call, so a reassignment of a.acl / a.fieldResolver (tests
// rebind these after construction; a policy reload can too) is honored rather
// than frozen at wiring time. The validator and analyzeService hold their reader
// as a value, so a construction-time-captured reader would go stale — this
// wrapper is the fix. It mirrors why luaWriteDeps is a method invoked per call.
type lateGatedReader struct{ app *App }

func (r lateGatedReader) reader() lua.EntityReader {
	return r.app.scriptReader(appRedactor(r.app))
}

func (r lateGatedReader) GetAddress(ctx context.Context, addr string) (*entity.Entity, error) {
	return r.reader().GetAddress(ctx, addr)
}

func (r lateGatedReader) ListEntities(ctx context.Context, q store.EntityQuery) iter.Seq2[*entity.Entity, error] {
	return r.reader().ListEntities(ctx, q)
}

// ListEntityHeaders resolves the gated reader per call like the rest of this
// type, then uses its header path when it has one.
//
// The type assertion is not a gate decision: every reader gatedScriptReader
// can return (ScriptReader, UnrestrictedReader, DenyReader) implements the
// header surface, so the fallback below is unreachable in production wiring
// and exists only so a narrower test double stays valid. It degrades to
// whole-entity gating — more data read, never less gating.
func (r lateGatedReader) ListEntityHeaders(
	ctx context.Context, q store.EntityQuery,
) iter.Seq2[store.EntityHeader, error] {
	reader := r.reader()
	if hr, ok := reader.(interface {
		ListEntityHeaders(context.Context, store.EntityQuery) iter.Seq2[store.EntityHeader, error]
	}); ok {
		return hr.ListEntityHeaders(ctx, q)
	}
	return func(yield func(store.EntityHeader, error) bool) {
		for e, err := range reader.ListEntities(ctx, q) {
			if err != nil {
				yield(store.EntityHeader{}, err)
				return
			}
			if !yield(store.HeaderOf(e), nil) {
				return
			}
		}
	}
}

func (r lateGatedReader) ListRelations(ctx context.Context, q store.RelationQuery) iter.Seq2[*entity.Relation, error] {
	return r.reader().ListRelations(ctx, q)
}

// ListRelationsPage resolves the gated reader per call, like ListRelations.
func (r lateGatedReader) ListRelationsPage(
	ctx context.Context, q store.RelationQuery,
) (store.Page[*entity.Relation], error) {
	return r.reader().ListRelationsPage(ctx, q)
}

// ListRelationsStrict is ListRelations with gate faults returned as errors
// ([visibility.ScriptReader.ListRelationsStrict]).
func (r lateGatedReader) ListRelationsStrict(
	ctx context.Context, q store.RelationQuery,
) iter.Seq2[*entity.Relation, error] {
	return r.reader().ListRelationsStrict(ctx, q)
}

// writeTargeter resolves the one face a script write edits.
type writeTargeter interface {
	WriteTarget(ctx context.Context, addr string) (entity.Ref, error)
}

// WriteTarget forwards to the live gated reader, refused like Family when
// the reader lacks it.
func (r lateGatedReader) WriteTarget(ctx context.Context, addr string) (entity.Ref, error) {
	wt, ok := r.reader().(writeTargeter)
	if !ok {
		return entity.Ref{}, errors.New("dataentry: script reader has no WriteTarget")
	}
	return wt.WriteTarget(ctx, addr)
}

// familyReader is the header-only "which faces of this id may the caller
// read" check a script write target needs.
type familyReader interface {
	Family(ctx context.Context, id string) (visibility.Family, bool, error)
}

// Family forwards to the live gated reader. Every reader gatedScriptReader
// returns provides it; one that did not would be a wiring bug, so it is
// refused rather than answered ungated.
func (r lateGatedReader) Family(ctx context.Context, id string) (visibility.Family, bool, error) {
	fr, ok := r.reader().(familyReader)
	if !ok {
		return visibility.Family{}, false, errors.New("dataentry: script reader has no Family")
	}
	return fr.Family(ctx, id)
}

// headerResolver is the gated batch re-load the analyze checks use for the
// ids they report.
type headerResolver interface {
	ResolveHeadersErr(ctx context.Context, refs []entity.Ref) (map[entity.Ref]visibility.ResolvedHeader, error)
}

// ResolveHeadersErr forwards to the live gated reader. Every reader
// gatedScriptReader returns provides it; one that did not would be a wiring
// bug, so it is refused rather than answered ungated.
func (r lateGatedReader) ResolveHeadersErr(
	ctx context.Context, refs []entity.Ref,
) (map[entity.Ref]visibility.ResolvedHeader, error) {
	hr, ok := r.reader().(headerResolver)
	if !ok {
		return nil, errors.New("dataentry: script reader has no ResolveHeadersErr")
	}
	return hr.ResolveHeadersErr(ctx, refs)
}

// ResolveIDsStrict resolves a validation batch through the live script reader.
func (r lateGatedReader) ResolveIDsStrict(ctx context.Context, ids []string) (map[string]store.EntityHeader, error) {
	hr, ok := r.reader().(interface {
		ResolveIDsStrict(context.Context, []string) (map[string]store.EntityHeader, error)
	})
	if !ok {
		return nil, visibility.ErrReaderUnavailable
	}
	return hr.ResolveIDsStrict(ctx, ids)
}

// EntityVersions forwards to the live gated reader, so a validation rule
// reads history as an action does. A reader without history answers
// store.ErrHistoryUnsupported, which the binding raises.
func (r lateGatedReader) EntityVersions(ctx context.Context, addr string) ([]store.VersionMeta, error) {
	hr, ok := r.reader().(lua.EntityVersionReader)
	if !ok {
		return nil, store.ErrHistoryUnsupported
	}
	return hr.EntityVersions(ctx, addr)
}

// VersionByTag forwards like [lateGatedReader.EntityVersions].
func (r lateGatedReader) VersionByTag(
	ctx context.Context, addr string, name store.VersionTagName,
) (*entity.Entity, store.VersionMeta, error) {
	tr, ok := r.reader().(lua.TaggedVersionReader)
	if !ok {
		return nil, store.VersionMeta{}, store.ErrHistoryUnsupported
	}
	return tr.VersionByTag(ctx, addr, name)
}

// EntityVersion forwards like [lateGatedReader.EntityVersions].
func (r lateGatedReader) EntityVersion(
	ctx context.Context, addr string, n int,
) (*entity.Entity, store.VersionMeta, error) {
	hr, ok := r.reader().(lua.EntityVersionReader)
	if !ok {
		return nil, store.VersionMeta{}, store.ErrHistoryUnsupported
	}
	return hr.EntityVersion(ctx, addr, n)
}

// lateGatedTracer is the tracer.Tracer counterpart of lateGatedReader: it
// resolves the gated tracer (scriptTracer, which prunes hidden nodes and fails
// closed) from the LIVE App per call, so a rule's rela.trace_from/trace_to/
// find_path cannot walk into entities the requester cannot see. Wired into the
// validator's ReadDeps.Tracer so the traversal seam is gated by construction,
// not left safe only because a Lua message never reaches the wire (code review).
type lateGatedTracer struct{ app *App }

func (t lateGatedTracer) tracer() tracer.Tracer {
	return t.app.scriptTracer(appRedactor(t.app))
}

func (t lateGatedTracer) TraceFrom(ctx context.Context, id string, maxDepth int) *tracer.TraceResult {
	return t.tracer().TraceFrom(ctx, id, maxDepth)
}

func (t lateGatedTracer) TraceTo(ctx context.Context, id string, maxDepth int) *tracer.TraceResult {
	return t.tracer().TraceTo(ctx, id, maxDepth)
}

func (t lateGatedTracer) FindPath(ctx context.Context, fromID, toID string) []tracer.PathStep {
	return t.tracer().FindPath(ctx, fromID, toID)
}

func (t lateGatedTracer) FindOrphans(ctx context.Context) ([]tracer.Orphan, error) {
	return t.tracer().FindOrphans(ctx)
}

func (t lateGatedTracer) HasCycle(ctx context.Context, startID string) bool {
	return t.tracer().HasCycle(ctx, startID)
}

// elevationRecorder adapts the audit sink onto lua.ElevationRecorder for an
// elevated document render. It returns the interface type so a nil sink
// yields a real nil rather than a typed nil that passes lua's nil guard and
// panics on first use.
func elevationRecorder(sink audit.Audit) lua.ElevationRecorder {
	if sink == nil {
		return nil
	}
	return audit.NewElevationRecorder(sink)
}

// refusalRecorder adapts the audit sink onto lua.RefusalRecorder. It returns
// the interface type for the reason given on elevationRecorder.
func refusalRecorder(sink audit.Audit) lua.RefusalRecorder {
	if sink == nil {
		return nil
	}
	return audit.NewRefusalRecorder(sink)
}

// gatedScriptReader builds the ACL-bound read-out handle from an acl
// implementation directly (not App.acl), so it can be wired at CONSTRUCTION
// time — before the App receiver exists — for the validator's read deps. Under
// NopACL it degrades to the raw store (byte-identical to pre-ACL); under a
// Declarative policy it row-gates + field-redacts, resolving the principal from
// ctx per call; a construction fault REFUSES (DenyReader) rather than reading
// ungated. Same policy the per-request App.scriptReader wraps. history serves
// rela.history, rela.get_version and, when it carries tags,
// rela.version_by_tag; its zero value leaves scripts without them.
func gatedScriptReader(
	aclImpl acl.ACL, store store.Store, history scriptHistory,
	redactor visibility.FieldRedactor, order visibility.ResolverOption, world store.WorldScope,
) lua.EntityReader {
	d, ok := aclImpl.(*acl.Declarative)
	if !ok || d == nil {
		return visibility.Unrestricted(store, order).WithWorld(visibility.WorldOf(world)).
			WithHistory(history.reader(), history.tags, history.schema)
	}
	gate, err := visibility.NewDeclarativeGate(d, world)
	if err != nil {
		slog.Error("dataentry: ACL gate unavailable; script reads REFUSED", "err", err)
		return visibility.DenyReader{}
	}
	reader, err := visibility.NewPolicyReader(gate, redactor, store, order)
	if err != nil {
		slog.Error("dataentry: policy reader unavailable; script reads REFUSED", "err", err)
		return visibility.DenyReader{}
	}
	sr, err := visibility.NewScriptReader(reader, store, gate)
	if err != nil {
		slog.Error("dataentry: script reader unavailable; script reads REFUSED", "err", err)
		return visibility.DenyReader{}
	}
	return sr.WithWorld(visibility.WorldOf(world)).WithHistory(history.reader(), history.tags, history.schema)
}

// scriptHistory is what a script reader serves history from: the version
// service and, when wired, the version tag lookup.
type scriptHistory struct {
	versions store.VersionService
	tags     visibility.VersionTagReader

	// schema serves versions written under a type the schema no longer
	// declares; nil refuses them (see visibility.ScriptReader.WithHistory).
	schema visibility.EntitySchema
}

// historySchema is meta as the schema a script reader serves history under,
// or nil without one: a nil *Metamodel in the interface would not read as
// absent.
func historySchema(meta *metamodel.Metamodel) visibility.EntitySchema {
	if meta == nil {
		return nil
	}
	return meta
}

// reader returns the version service as a history reader, or a genuinely nil
// interface when there is none, so the reader's nil check holds.
func (h scriptHistory) reader() store.HistoryReader {
	if h.versions == nil {
		return nil
	}
	return h.versions
}

// versionTagWiring is the pair [SetVersionTags] installs.
type versionTagWiring struct {
	writer lua.VersionTagWriter
	reader visibility.VersionTagReader
}

// SetVersionTags gives scripts the version tag bindings (TKT-VO6VG9):
// writer backs rela.tag_version and rela.untag_version in action scripts
// only, reader backs rela.version_by_tag on every script read surface. A
// package function to keep App small. Call it before serving.
//
// Nil: either may be nil, and the bindings it backs are then absent
// (writer) or raise as on a backend without history (reader).
func SetVersionTags(a *App, writer lua.VersionTagWriter, reader visibility.VersionTagReader) {
	a.versionTags = versionTagWiring{writer: writer, reader: reader}
}

// SetOAuthTokens gives action scripts rela.oauth (TKT-01KZSO). Only an
// action whose `capabilities.tokens` names a connection sees the binding. A
// package function to keep App small. Call it before serving.
//
// Nil: accepted; rela.oauth then reports not_configured.
func SetOAuthTokens(a *App, t lua.OAuthTokens) { a.oauth = t }

// luaHostWiring is the host config and seams [SetLuaHost] stores.
type luaHostWiring struct {
	host  lua.HostConfig
	seams lua.Seams
}

// SetLuaHost gives the App's script runtimes the host config and Lua seams
// of the services it serves (appbuild.LuaHost). A package function to keep
// App small. Call it before serving.
//
// Nil host: accepted for an App outside tenant mode; the runtime then reads
// the project's .rela directory. In tenant mode script.NewWriterRuntime
// refuses a runtime without a host config, so a missed call fails closed.
func SetLuaHost(a *App, host lua.HostConfig, seams lua.Seams) {
	a.luaHost = luaHostWiring{host: host, seams: seams}
}

// scriptTraversalGate authorizes a validation rule's traversal under the same
// tier as [gatedScriptReader], resolved at call time because a.acl is set
// after construction. Deriving both from a.acl, not from the request on ctx,
// keeps a rule's related() from seeing more than its reads: a ctx without the
// middleware's read gate is refused under a policy, not answered ungated.
func scriptTraversalGate(a *App) relresolve.Gate {
	return func(ctx context.Context, candidateType string, hop acl.TraversalHop) (*store.RelationPredicate, error) {
		d, ok := a.acl.(*acl.Declarative)
		if !ok || d == nil {
			return relresolve.Ungated(ctx, candidateType, hop)
		}
		gate, err := visibility.NewDeclarativeGate(d, defaultWorldScope(a.worlds))
		if err != nil {
			// coverage-ignore: invariant: d is non-nil here
			return nil, fmt.Errorf("%w: %w", acl.ErrTraversalUnsupported, err)
		}
		return gate.GateTraversal(ctx, candidateType, hop)
	}
}

// scriptTracer wraps the tracer in the visibility decorator when a
// Declarative policy is configured. Trace bindings are unchanged either
// way — pruning happens inside the decorator.
//
// Construction faults REFUSE ([visibility.DenyTracer]) for the same reason
// as App.scriptReader: traversal is a read, and an unattended caller must
// not silently walk the whole graph.
func (a *App) scriptTracer(redactor visibility.FieldRedactor) tracer.Tracer {
	d, ok := a.acl.(*acl.Declarative)
	if !ok || d == nil {
		return a.tracer
	}
	gate, err := visibility.NewDeclarativeGate(d, defaultWorldScope(a.worlds))
	if err != nil {
		slog.Error("dataentry: ACL gate unavailable; traversal REFUSED", "err", err)
		return visibility.DenyTracer{}
	}
	res, err := visibility.NewResolver(gate, redactor, a.store, familiesOption(a))
	if err != nil {
		slog.Error("dataentry: resolver unavailable; traversal REFUSED", "err", err)
		return visibility.DenyTracer{}
	}
	gatable, ok := a.tracer.(visibility.EdgeGatable)
	if !ok {
		slog.Error("dataentry: tracer cannot gate edges; traversal REFUSED", "tracer", fmt.Sprintf("%T", a.tracer))
		return visibility.DenyTracer{}
	}
	vt, err := visibility.NewVisibleTracer(gatable, res, a.store, defaultWorldScope(a.worlds))
	if err != nil {
		slog.Error("dataentry: visible tracer unavailable; traversal REFUSED", "err", err)
		return visibility.DenyTracer{}
	}
	return vt
}

// SetCalDAVAliases installs the CalDAV alias service. Without it the CalDAV
// routes are not registered.
func (a *App) SetCalDAVAliases(s *caldavalias.Service) { a.caldavAliases = s }

// NewApp creates and initializes an App. Callers pass in the
// primitives (fs, paths, meta, store) plus the services that depend
// on workspace assembly: entityManager (the production write path)
// and searcher (the live full-text index). Everything else — state.KV,
// config.Loader, tracer, templater, validator — is constructed
// locally.
//
// The store-level file watcher (live-reload of external entity /
// relation edits) is feature-detected on `st` inside
// [App.StartWatching] via the [storeWatcher] interface; callers do
// not wire it.
//
//nolint:funlen // composition root: validates and wires many optional collaborators, each guarded independently; the branches are wiring steps, not shared logic to extract.
func NewApp(
	fs storage.FS,
	paths *project.Context,
	files config.Loader,
	templater templating.Templater,
	meta *metamodel.Metamodel,
	st store.Store,
	versions store.VersionService,
	em *entitymanager.Manager,
	searcher search.Searcher,
	visibleSearcher search.VisibleSearcher,
	aclImpl acl.ACL,
	fieldResolver FieldVerdictResolver,
	auditSink audit.Audit,
	stateKV state.KV,
	commandAuthz commandAuthorizer,
	worlds WorldLookup,
) (*App, error) {
	if files == nil {
		return nil, errors.New("httpapi.NewApp: files is required (wire appbuild's Services.ProjectFiles())")
	}
	if templater == nil {
		return nil, errors.New("httpapi.NewApp: templater is required (wire appbuild's Services.Templater())")
	}
	assets, ok := files.(ProjectAssets)
	if !ok {
		return nil, fmt.Errorf("httpapi.NewApp: files (%T) must support Stat and Dirs to serve custom/ and apps/", files)
	}
	for _, req := range []struct {
		missing bool
		msg     string
	}{
		{meta == nil, "meta is required"},
		{worlds == nil, "worlds are required"},
		{st == nil, "store is required"},
		{em == nil, "entityManager is required"},
		{searcher == nil, "searcher is required"},
		{visibleSearcher == nil, "visibleSearcher is required (wire appbuild's Services.VisibleSearcher)"},
		{aclImpl == nil, "acl is required (use acl.NopACL{} to opt out)"},
		{fieldResolver == nil, "fieldResolver is required (pass NopFieldVerdictResolver{} for permissive default)"},
		{auditSink == nil, "auditSink is required (pass audit.Nop{} to opt out)"},
		{stateKV == nil, "stateKV is required (wire appbuild's Services.State())"},
		{commandAuthz == nil, "commandAuthz is required " +
			"(use SelectCommandAuthorizer, or UngatedCommandAuthorizer() for a loopback/in-process server)"},
	} {
		if req.missing {
			return nil, errors.New("httpapi.NewApp: " + req.msg)
		}
	}
	attachmentOwner, ownerErr := entitymanager.AttachmentsOf(em)
	if ownerErr != nil && metamodel.HasFileProperties(meta) {
		return nil, fmt.Errorf("httpapi.NewApp: %w", ownerErr)
	}
	attachmentOwner = attachmentOwner.WithWriteRecheck()
	cfgLoader := files
	kv := stateKV
	trc, err := tracer.New(st, defaultWorldScope(nil))
	if err != nil {
		return nil, fmt.Errorf("dataentry: tracer: %w", err)
	}

	cfgData, err := cfgLoader.Load(context.Background(), ConfigFile)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", ConfigFile, err)
	}
	cfg, err := loadConfig(cfgData, meta, paths.Root, cfgLoader)
	if err != nil {
		return nil, err
	}
	if avatarErr := checkAvatarUserType(cfg.Account, aclImpl, meta); avatarErr != nil {
		return nil, fmt.Errorf("invalid %s: %w", ConfigFile, avatarErr)
	}
	warnListVisibilityConflicts(cfg, meta, aclImpl)

	entCount, _ := st.CountEntities(context.Background(), store.EntityQuery{Faces: store.AllFaces()})
	relCount, _ := st.CountRelations(context.Background(), store.RelationQuery{})
	slog.Info("loaded project", "entities", entCount, "relations", relCount)

	styleMap, styledTypes := buildStyleMap(cfg, meta)

	families := &appFamilies{}
	visible, err := newVisibleReader(st, families.scope)
	if err != nil {
		return nil, err
	}

	feed, err := changefeed.New()
	if err != nil {
		return nil, err
	}

	scriptEngine := script.NewEngine()
	app := &App{
		fs:                fs,
		paths:             paths,
		store:             st,
		versions:          versions,
		entityManager:     em,
		gated:             entitymanager.FieldGated(em),
		recreator:         entitymanager.Recreator{M: em},
		searcher:          searcher,
		visibleSearcher:   visibleSearcher,
		visibleReader:     visible,
		reader:            entityReader{store: st},
		tracer:            trc,
		cfgLoader:         cfgLoader,
		assets:            assets,
		kv:                kv,
		acl:               aclImpl,
		broker:            newEventBroker(),
		feed:              feed,
		scriptEngine:      scriptEngine,
		fieldResolver:     fieldResolver,
		auditSink:         auditSink,
		attachmentOwner:   attachmentOwner,
		attachmentUploads: attachment.NewLimiter(attachment.DefaultMaxUploads),
	}
	families.app = app
	app.live = newLiveHub(func() *metamodel.Metamodel { return app.State().Meta })
	app.sse = newSSEHandler(app)
	app.gitAPI = newGitHandler(app)
	app.schemaAPI = newSchemaHandler(app, templater)
	app.conflictsAPI = newConflictsHandler(app)
	app.analyzeAPI = newAnalyzeHandler(app)
	app.lists = newListPipeline(app)
	app.entities = newEntityReadHandler(app)
	app.faceEdges = faceEdgesOf(app)
	app.documents = newDocumentService(lateGatedReader{app}, kv, paths.Root, scriptEngine, app.luaWriteDeps,
		func() documentElevation {
			return documentElevation{
				Reader: visibility.Unrestricted(st, familiesOption(app)).
					WithWorld(visibility.WorldOf(defaultWorldScope(app.worlds))),
				Recorder: elevationRecorder(app.auditSink),
			}
		})

	ts, tsErr := wireTypeChanges(em, copyEdgeGate{
		affordances: func() affordanceService { return app.affordances },
		visible:     app.visibleReader,
	}, newCopyRuleChecker(app), app.State, viewMention(app))
	if tsErr != nil {
		return nil, fmt.Errorf("httpapi.NewApp: %w", tsErr)
	}
	app.copies, app.conversions, app.taskItems = ts.copies, ts.conversions, ts.taskItems

	app.affordances = affordanceService{
		acl:          func() acl.ACL { return app.acl },
		resolver:     func() FieldVerdictResolver { return app.fieldResolver },
		store:        st,
		meta:         func() *metamodel.Metamodel { return app.State().Meta },
		family:       app.visibleReader.family,
		sourceRow:    app.reader.writePrepRow,
		sourceFamily: readableFamilyOf(app.reader, app.visibleReader),
		readable:     app.visibleReader.filterVisible,
		planEdges: edgeReader{
			meta:    func() *metamodel.Metamodel { return app.State().Meta },
			reader:  app.reader,
			visible: app.visibleReader,
		}.plan,
		copies:           ts.copyOffers,
		conversions:      ts.conversionOffers,
		taskItems:        ts.taskItemOffers,
		schema:           app.State,
		actionConditions: func() ViewConditionFunc { return app.viewConditions },
	}

	app.serializer = entitySerializer{affordances: app.affordances}

	if valErr := wireValidation(app, meta, defaultWorldScope(nil)); valErr != nil {
		return nil, valErr
	}

	viewReader, viewReaderErr := visibility.NewPolicyReader(ctxRowGate{}, appRedactor(app), app.store,
		visibility.WithFamilies(families.scope))
	if viewReaderErr != nil {
		return nil, fmt.Errorf("dataentry: wire view reader: %w", viewReaderErr)
	}
	app.viewReader = viewReader

	app.settings = newSettingsService(kv)

	palette, paletteErr := newPaletteService(kv, cfg.Palette)
	if paletteErr != nil {
		return nil, fmt.Errorf("load user palette: %w", paletteErr)
	}
	app.palette = palette

	logo, logoErr := newLogoStore(kv)
	if logoErr != nil {
		return nil, fmt.Errorf("load user logo: %w", logoErr)
	}
	app.logo = logo

	app.views = newViewsHandler(app, st, logo)

	app.queries = newQueryService(app)

	app.gantt = newGanttHandler(app, st)
	app.sankey = newSankeyHandler(app, st, app.gantt)

	app.commands = &commandHandler{
		jobs:        newCommandJobs(jobWaker(app)),
		schema:      app.State,
		services:    app.Services,
		projectRoot: app.ProjectRoot,
		schemaFile:  func() string { return filepath.Base(app.paths.SchemaPath) },
		executeView: app.views.executeViewWhole,
		authz:       commandAuthz,
		files:       newCommandFileStore(),
		redactor:    appRedactor(app),
		visible:     app.visibleReader,
	}

	app.schema.Publish(&Schema{
		Cfg:         cfg,
		Meta:        meta,
		StyleMap:    styleMap,
		StyledTypes: styledTypes,
		OpenAPIGen: openapi.New(meta, openapi.Config{
			Title:       cfg.App.Name + " API",
			Description: cfg.App.Description,
			Version:     "1.0.0",
		}),
	})

	if cfg.Git != nil && cfg.Git.Enabled && git.IsRepo(paths.Root) {
		app.gitOps = git.NewOps(paths.Root, *cfg.Git)
	}

	if paths != nil {
		if err := cmdexec.CheckProjectNotExposed(paths.Root); err != nil {
			return nil, fmt.Errorf("httpapi.NewApp: %w", err)
		}
	}
	runner, rerr := attachment.NewCmdRunner(attachmentCmdTimeout, store.MaxAttachmentBytes)
	if rerr == nil {
		app.attachmentRunner = runner
		slog.Info("external command confinement", "detail", runner.Describe())
		probeAttachmentCommands(meta, runner)
		warnIfNoSandboxReadPaths(meta, cfg.Documents, runtime.GOOS, map[cmdexec.Purpose][]string{
			cmdexec.PurposeScan:      cmdexec.HostReadOnly(cmdexec.PurposeScan),
			cmdexec.PurposeTransform: cmdexec.HostReadOnly(cmdexec.PurposeTransform),
		}, !cmdexec.UnconfinedByDefault())
	} else {
		slog.Warn("attachments: command runner unavailable; scan/transform disabled", "err", rerr)
	}
	var reporter sandboxReporter
	if rerr == nil {
		reporter = runner
	}
	warnIfScanCannotRun(meta, reporter, rerr)

	export, exportErr := newExportHandler(app)
	if exportErr != nil {
		return nil, exportErr
	}
	app.export = export
	app.export.probeTransforms()

	app.comments = newCommentsHandler(app, app.gated)

	pilesH, pilesErr := newPilesHandler(app)
	if pilesErr != nil {
		return nil, pilesErr
	}
	app.piles = pilesH

	app.nextActions = newNextActionHandler(app)

	app.attachments = &attachmentHandler{
		schema:      app.State,
		store:       st,
		runner:      func() attachment.CommandRunner { return app.attachmentRunner },
		reader:      app.reader,
		visible:     app.visibleReader,
		serializer:  app.serializer,
		acl:         func() acl.ACL { return app.acl },
		audit:       func() audit.Audit { return app.auditSink },
		fields:      func() FieldVerdictResolver { return app.fieldResolver },
		faceEdges:   app.faceEdges,
		affordances: app.affordances,
		owner:       app.attachmentOwner,
		uploads:     app.attachmentUploads,
		provision:   newProvisionSeam(app),
	}

	app.write = &writeHandler{
		schema:         app.State,
		rollups:        newRollupSource(app),
		store:          st,
		manager:        grantedManager{em},
		gated:          app.gated,
		softDeletes:    softDeletesFor(em),
		ifMatchDeletes: entitymanager.IfMatchDeletes{M: em},

		reader:      app.reader,
		serializer:  app.serializer,
		affordances: app.affordances,
		acl:         func() acl.ACL { return app.acl },
		audit:       func() audit.Audit { return app.auditSink },
		visible:     app.visibleReader,
		denyAfford:  app.denyAffordance,
		computeETag: app.entities.computeEntityETag,
		faceEdges:   app.faceEdges,
		readVisible: func(ctx context.Context, typeName string, ref entity.Ref) (*entity.Entity, bool, error) {
			return app.visibleReader.addressRef(ctx, typeName, ref)
		},
		planEdges: edgeReader{
			meta:    func() *metamodel.Metamodel { return app.State().Meta },
			reader:  app.reader,
			visible: app.visibleReader,
		}.plan,
		engine:           func() *script.Engine { return app.scriptEngine },
		luaDeps:          app.luaWriteDeps,
		versionTags:      func() lua.VersionTagWriter { return app.versionTags.writer },
		oauth:            func() lua.OAuthTokens { return app.oauth },
		attachRender:     func() lua.AttachRenderer { return actionAttachRenderer(app) },
		attachFile:       func() lua.AttachFiler { return actionAttachFiler(app) },
		detachFile:       func() lua.FileDetacher { return actionFileDetacher(app) },
		records:          func() lua.RecordAppender { return app.records.scriptAppender() },
		elevatedUpdates:  elevatedUpdatesFor(em),
		fullScriptDetail: app.allowFullScriptDetail,
		paths:            paths,
		provision:        newProvisionSeam(app),
	}
	app.batch = newBatchHandler(app, st, em)

	if metamodel.NewAttachmentPolicy(meta).HasUnconfiguredScan() {
		slog.Warn("attachments: no virus scanner configured for file properties; "+
			"set attachments.scan_cmd to enable scanning, or `scan: off` on the property to silence this",
			"docs", "docs/attachment-security.md")
	}

	app.setWorlds(worlds)
	return app, nil
}

// loadConfig turns the raw bytes of app.yaml into a validated,
// normalized Config. It is the single pipeline for both startup (NewApp) and
// hot reload (App.reloadConfig), so a config the server would refuse at boot
// is refused on reload too (TKT-IMBOK). Deprecated syntax is read through
// in-memory migrations. It logs non-fatal config warnings.
//
// Nil: never returned with a nil error.
func loadConfig(cfgData []byte, meta *metamodel.Metamodel, root string, files lua.ProjectFiles) (*Config, error) {
	configPath := filepath.Join(root, ConfigFile)
	migrated, err := migration.MigrateBytes(configPath, cfgData, migration.FileTypeDataEntry, nil)
	if err != nil {
		return nil, err
	}
	migration.WarnApplied(configPath, migrated.Applied)
	cfgData = migrated.Data

	var cfg Config
	if unmarshalErr := yaml.Unmarshal(cfgData, &cfg); unmarshalErr != nil {
		return nil, migrated.Explain(fmt.Errorf("parsing %s: %w", ConfigFile, unmarshalErr))
	}

	if validationErr := ValidateConfig(cfgData, &cfg, meta); validationErr != nil {
		return nil, migrated.Explain(fmt.Errorf("invalid %s: %w", ConfigFile, validationErr))
	}

	dataentryconfig.NormalizeCalendars(&cfg)
	dataentryconfig.NormalizeGantts(&cfg)
	dataentryconfig.NormalizeSankeys(&cfg)
	dataentryconfig.NormalizeListGroupBy(&cfg)

	for id, action := range cfg.Actions {
		if action.Script == "" {
			continue
		}
		if err := script.CheckActionScriptExists(context.Background(), files, action.Script); err != nil {
			return nil, fmt.Errorf("invalid %s: action %q: %w", ConfigFile, id, err)
		}
	}

	if err := checkDocumentScripts(cfg.Documents, files); err != nil {
		return nil, err
	}

	if err := checkExportRenderScripts(&cfg, files); err != nil {
		return nil, err
	}

	for _, w := range CollectConfigWarnings(&cfg, meta) {
		slog.Warn("data-entry config warning", "detail", w)
	}

	warnUngatedMailActionsFromFiles(cfg.Actions, files)
	return &cfg, nil
}

// checkExportRenderScripts verifies every configured export render override
// resolves to a real script under scripts/, for the same reason and by the
// same mechanism as the documents:/actions: checks in NewApp — an operator
// should learn about a typo'd path at boot, not on someone's first export.
//
// Both override kinds are checked. The per-type one (views.<type>.export_render)
// went unverified until the per-list one was added, which was an oversight
// rather than a decision.
func checkExportRenderScripts(cfg *Config, files lua.ProjectFiles) error {
	for id, list := range cfg.Lists {
		if list.ExportRender == "" {
			continue
		}
		if err := script.CheckDocumentScriptExists(context.Background(), files, list.ExportRender); err != nil {
			return fmt.Errorf("invalid %s: list %q: export_render: %w", ConfigFile, id, err)
		}
	}
	for id, view := range cfg.Views {
		if view.ExportRender == "" {
			continue
		}
		if err := script.CheckDocumentScriptExists(context.Background(), files, view.ExportRender); err != nil {
			return fmt.Errorf("invalid %s: view %q: export_render: %w", ConfigFile, id, err)
		}
	}
	return nil
}

// The server-rendered nav-enrichment path (NavItem/NavGroup/NavElement,
// enrichNavEntry, navElements) and the active-list resolvers
// (activeListForEntityType, activeListFromReferer, resolveActiveList) are
// deleted: nothing outside their own tests called them since the SPA took
// over navigation, and enrichNavEntry counted entities from the RAW store
// — leaking existence counts of ACL-hidden entities (#1043).

// coverage-ignore: requires running workspace, tested via e2e

// firstNavTarget returns the first navigable item from the navigation config,
// walking into groups as needed.
func firstNavTarget(nav []NavigationEntry) *NavigationEntry {
	for i := range nav {
		if nav[i].IsGroup() {
			if target := firstNavTarget(nav[i].Items); target != nil {
				return target
			}
			continue
		}
		return &nav[i]
	}
	return nil
}

// ProjectName returns the display name of the loaded project.
func (a *App) ProjectName() string {
	return a.State().Cfg.App.Name
}

// ProjectRoot returns the root directory of the loaded project.
func (a *App) ProjectRoot() string {
	return a.paths.Root
}

// autoColors assigns colors to enum values that have no explicit style, as
// bare-hue style classes. The order is fixed: changing it would recolor every
// project that relies on it.
var autoColors = []string{
	"badge-blue", "badge-purple", "badge-green", "badge-orange", "badge-yellow", "badge-red", "badge-gray",
}

func buildStyleMap(
	cfg *Config, meta *metamodel.Metamodel,
) (styleMap map[string]map[string]string, styledTypes map[string]bool) {
	sm := make(map[string]map[string]string)
	st := make(map[string]bool)

	for typeName, valueColors := range cfg.Styles {
		sm[typeName] = make(map[string]string)
		st[typeName] = true
		for val, color := range valueColors {
			c, err := dataentryconfig.ParseColor(color, cfg.OperatorColors())
			if err != nil {
				sm[typeName][val] = "badge-gray"
				continue
			}
			sm[typeName][val] = c.StyleClass()
		}
	}

	for typeName, ct := range meta.Types {
		if _, alreadyStyled := sm[typeName]; alreadyStyled {
			continue
		}
		sm[typeName] = make(map[string]string)
		st[typeName] = true
		for i, val := range ct.Values {
			sm[typeName][val] = autoColors[i%len(autoColors)]
		}
	}

	return sm, st
}

// newViewsHandler builds the view surface's collaborator set. NewApp and the
// handler tests both use it, so the test wiring cannot drift from production.
// The closures are late-bound: tests reassign app.acl after construction, and
// [SetWorldNeighbors] runs after this point in NewApp.
func newViewsHandler(app *App, st store.Store, logo *logoStore) *viewsHandler {
	return &viewsHandler{
		schema:         app.State,
		store:          st,
		reader:         app.reader,
		serializer:     app.serializer,
		affordances:    app.affordances,
		pilesAvailable: func(ctx context.Context) bool { return app.piles.available(ctx) },
		audit:          func(ctx context.Context) (bool, bool) { return sidebarAudit(ctx, app.auditRead, app.acl) },
		viewReader:     app.viewReader,
		visible:        app.visibleReader,
		services:       app.Services,
		logo:           logo,
		aclImpl:        func() acl.ACL { return app.acl },
		viewConditions: func() ViewConditionFunc { return app.viewConditions },
		faceEdges:      app.faceEdges,
		rollups: rollupSource{
			schema: app.State, st: st,
			fields: func() visibility.FieldScoper { return app.fieldResolver },
		},
	}
}

// wireValidation builds app's validator and analyze service over the gated
// reads, with world as the scripts' default world (RR-HKVULG). NewApp calls
// it and setWorlds calls it again, because the schema's default world
// is only known once the worlds are set.
//
// A free function rather than an App method, to keep App small.
func wireValidation(app *App, meta *metamodel.Metamodel, world store.WorldScope) error {
	gatedReader := lateGatedReader{app: app}
	readDeps := lua.ReadDeps{
		VisibleReader: gatedReader,
		Tracer:        lateGatedTracer{app: app},
		Searcher:      app.searcher,
		Meta:          meta,
		ProjectRoot:   app.paths.Root,
		Files:         app.cfgLoader,
		World:         world,
	}
	rows, err := validator.NewEntityRowPicker(meta, world, familiesScope(app.worlds, meta))
	if err != nil {
		return fmt.Errorf("httpapi: wire validation: %w", err)
	}
	val, err := newGatedValidator(gatedReader, scriptTraversalGate(app), meta, readDeps, app.store, rows)
	if err != nil {
		return err
	}
	app.validator = val
	app.ruleChecker = val
	app.analyzeAPI.svc = analyzeService{
		reads:     gatedReader,
		tracer:    lateGatedTracer{app: app},
		validator: val,
	}
	return nil
}

// newGatedValidator builds the request-path validator. gate must answer rule
// traversals under the same tier as reader.
func newGatedValidator(
	reader validator.EntityLister, gate relresolve.Gate, meta *metamodel.Metamodel, deps lua.ReadDeps,
	st store.GraphQueryer, rows validator.EntityRowPicker,
) (*validator.GenericValidator, error) {
	b, err := relresolve.NewStoreBinder(meta, gate, st)
	if err != nil {
		return nil, fmt.Errorf("dataentry: validator traversals: %w", err)
	}
	val, err := validator.New(reader, meta, deps, b, rows)
	if err != nil {
		return nil, fmt.Errorf("dataentry: validator: %w", err)
	}
	return val, nil
}

// checkDocumentScripts verifies document scripts can be read. Shell-command
// documents are not checkable this way (the binary may be on PATH at render
// time but unavailable now); Lua scripts live in scripts/ under the project
// root so existence can be verified upfront.
func checkDocumentScripts(docs map[string]DocumentConfig, files lua.ProjectFiles) error {
	for id, doc := range docs {
		if doc.Script == "" {
			continue
		}
		if err := script.CheckDocumentScriptExists(context.Background(), files, doc.Script); err != nil {
			return fmt.Errorf("invalid %s: document %q: %w", ConfigFile, id, err)
		}
	}
	return nil
}
