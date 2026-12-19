// Package appbuild assembles the focused services every project
// entry point (rela-server, rela-desktop, future bindings) needs from
// a project directory. It replaces the legacy workspace.Discover path
// for those entry points: callers receive a [Services] holding
// individually-constructed collaborators (store, metamodel,
// entitymanager, searcher, tracer, validator, templater, config
// loader, state KV) rather than a god-object.
//
// What's not here, and why:
//
//   - lua.WriteDeps: derived per-invocation from the static lua read
//     deps plus the per-call write handle. Built by callers that
//     actually invoke scripts (scheduler tick, script command,
//     automation cascade) — see [Services.LuaWriteDeps].
//   - lua.Cache: an implementation detail of *script.Engine. Callers
//     that need it ask the engine via [Services.ScriptEngine].
//   - File watching: each domain owns its own watch story
//     (fsstore self-watches; httpapi subscribes to app.yaml).
//     [Services] has no watcher methods.
package appbuild

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/audit/sqlaudit"
	"github.com/Sourcehaven-BV/rela/internal/autocascade"
	"github.com/Sourcehaven-BV/rela/internal/caldavalias"
	"github.com/Sourcehaven-BV/rela/internal/channels"
	"github.com/Sourcehaven-BV/rela/internal/comments"
	"github.com/Sourcehaven-BV/rela/internal/computed"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/datamigration"
	"github.com/Sourcehaven-BV/rela/internal/datamigration/memmigstate"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/flowengine"
	"github.com/Sourcehaven-BV/rela/internal/flowrun"
	"github.com/Sourcehaven-BV/rela/internal/hostconfig"
	"github.com/Sourcehaven-BV/rela/internal/idproles"
	"github.com/Sourcehaven-BV/rela/internal/jobs"
	"github.com/Sourcehaven-BV/rela/internal/lease"
	"github.com/Sourcehaven-BV/rela/internal/lock"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/mailbrand"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/piles"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/readtime"
	"github.com/Sourcehaven-BV/rela/internal/realtime"
	"github.com/Sourcehaven-BV/rela/internal/records"
	"github.com/Sourcehaven-BV/rela/internal/relresolve"
	"github.com/Sourcehaven-BV/rela/internal/rollup"
	"github.com/Sourcehaven-BV/rela/internal/rootfs"
	"github.com/Sourcehaven-BV/rela/internal/s3blob/s3cfg"
	"github.com/Sourcehaven-BV/rela/internal/savehook"
	"github.com/Sourcehaven-BV/rela/internal/schedulerstate"
	"github.com/Sourcehaven-BV/rela/internal/schedulerstate/kvstate"
	"github.com/Sourcehaven-BV/rela/internal/scopes"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/state"
	"github.com/Sourcehaven-BV/rela/internal/storage"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/templating"
	"github.com/Sourcehaven-BV/rela/internal/tokenstore"
	"github.com/Sourcehaven-BV/rela/internal/tracer"
	"github.com/Sourcehaven-BV/rela/internal/userstate"
	"github.com/Sourcehaven-BV/rela/internal/userstate/kvuserstate"
	"github.com/Sourcehaven-BV/rela/internal/userstate/memuserstate"
	"github.com/Sourcehaven-BV/rela/internal/validator"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	"github.com/Sourcehaven-BV/rela/internal/worlds"
)

// Services exposes the focused collaborators a project entry point
// needs as method accessors. Construct via [Discover] or [New].
//
// Method form (not exported fields) is the established pattern in
// this codebase: it lets *Services satisfy consumer-side service
// interfaces, such as the data-entry app's constructor inputs, through
// structural typing, without adapters at the wiring site. The scheduler
// takes the narrower [SchedulerWorkspace] instead.
//
// Every exported method is a one-line accessor for a collaborator this facade
// constructs; the count tracks the number of wired services, not an accreting
// public API. Versions() (TKT-N0IKN9) took it to 21 — a documented facade
// exception, not a ratchet target. ScheduledLuaWriteDeps() (TKT-ZF2DTV) takes
// it to 22: it is a scheduler.WorkspaceProvider interface method, so it must be
// exported; the two redactor-parameterized variants behind it are unexported
// precisely to keep this surface from growing by three. CalDAVAliases()
// (TKT-WAA092) takes it to 23: the alias service is constructed here and
// consumed by cmd/rela-server when wiring the data-entry App, so it has to
// cross the package boundary — there is no in-package caller to hide it behind.
// GatedReads() (TKT-UIR41P) takes it to 24: it returns the ACL-bound read
// handles an identity-bearing consumer needs, and it is deliberately ONE method
// returning a bundle rather than three accessors — the three handles must come
// from the same gate to stay consistent, and splitting them would both grow this
// surface by three and let a caller mix a gated reader with a raw tracer.
// UserState() (TKT-CXD0A4) takes it to 25, for the same reason as the others:
// the backend is chosen here (per build tag) and handed to the App at the
// wiring site.
//
// The exported count is the service-accessor surface: Services IS the wiring
// facade, so each new subsystem it composes adds one getter. Ratchet this down
// by splitting the bundle (TKT-N0IKN9), not by hiding an accessor.
//
// Develop raised this to 26; the three recipient-scoped scheduler methods
// take it to 29. They are exported because scheduler consumes them through
// narrow capability interfaces; they do not add general Services getters.
// Comments() (TKT-FIO205) takes it to 31: the commentary service is chosen and
// constructed here and handed to the App at the wiring site, exactly like
// CalDAVAliases() and UserState(). It is one more instance of the pattern this
// comment already describes — a new subsystem composed by the facade — not a
// new kind of growth, and the fix remains splitting the bundle (TKT-N0IKN9)
// rather than hiding the getter.
//
// 30 → 33 (TKT-NU247U): [Services.CloseAssembly] and [Services.Base], the two
// halves of re-assembling a base against an already-open store, plus the
// getter develop added alongside them. All are lifecycle operations on THIS
// bundle rather than new getters onto its contents, so they belong here and
// not on a narrower type.
//
// 33 → 34 (TKT-XCJ0Y2): [Services.MigState], the per-store migration record.
// It is a genuine sibling of [Services.State] rather than a getter onto it —
// state.KV is node-local cache, this describes what the CONTENT conforms to,
// and the two have different backends for that reason. The CLI needs it to
// build the `rela migrate` commands, and this bundle is the only boundary it
// can cross. Still a ratchet target under TKT-N0IKN9.
//
// 34 → 35 (BUG-TKL08E): Services.SchedulerState, a scheduler.WorkspaceProvider
// method. The run-state backend is chosen here to match the job queue's reach,
// the same per-recipe choice as [Services.MigState].
//
// 36 → 37 (TKT-K3RJLH): [Services.Piles], the per-user piles service. Its
// backend is a per-recipe choice like [Services.UserState], and every surface
// (data entry, Lua, automations, MCP) reaches it through this bundle. The same
// method takes the total from 40 to 41. Still a ratchet target under
// TKT-N0IKN9.
//
// 37 → 38 (TKT-USQBMG6): [Services.AuditLog], the database audit log for
// `rela audit`. It is typed so the CLI does not reach it through a type
// assertion on Config.Audit. Total 41 → 42. Still a ratchet target.
//
// 38 → 32, total 42 → 35 (TKT-N0IKN9 slice S1): the scheduler methods (Jobs,
// SchedulerState, ScheduledLuaWriteDeps, the for_each and mail-template
// methods) moved onto [SchedulerWorkspace], built by [Services.Scheduler].
//
//plimsoll:max-exported-methods=32
//plimsoll:max-methods=35
type Services struct {
	// overrides are the recipe's database handles this assembly was built
	// with, handed on by [SharedBase.ForReassembly].
	overrides backendOverrides
	fs        storage.FS
	paths     *project.Context
	meta      *metamodel.Metamodel
	store     store.Store
	// worlds is the compiled world set, carried so a caller can build a
	// world-bound read surface (WorldSurface). Tenant-independent and
	// metamodel-derived, like meta — it is copied from the SharedBase
	// rather than recompiled per assembly.
	worlds worlds.Compiled
	// versions is the content-versioning service (history reads, version writes,
	// purge), a separate concern injected by the backend recipe — nil on builds
	// without versioning (fs/mem; fsstore uses git). Consumers bind the narrow
	// sub-interface they need; the umbrella is the nil-able field type only.
	versions store.VersionService
	searcher search.Searcher
	// visibleSearcher is the ACL-scoped search seam (TKT-BA8BSX):
	// the generic search.NewVisible wrapper on the fs/memory builds,
	// the pgstore-native implementation on the postgres build.
	visibleSearcher search.VisibleSearcher
	userState       userstate.Store
	entityManager   *entitymanager.Manager
	// attachLocker is the manager's attachment lock. A re-assembly reuses it
	// (see [SharedBase.ForReassembly]) so writes under the old and the new
	// schema still exclude each other.
	attachLocker   lock.Locker
	tracer         tracer.Tracer
	validator      validator.Validator
	templater      templating.Templater
	cfgLoader      config.Loader
	stateKV        state.KV
	migState       datamigration.StateStore
	schedulerState schedulerstate.Store
	// jobQueue is the background-job seam (TKT-YOED3R). Its backend is a
	// per-tier choice made by the recipe: ephemeral in-process on fs/mem,
	// durable PostgreSQL on the postgres build. Torn down in Close.
	jobQueue      jobs.Queue
	caldavAliases *caldavalias.Service
	// piles is the per-user piles service, built per assembly so its owner
	// check follows the current ACL.
	//
	// Nil: never, once assembled; every build has a backend.
	piles *piles.Service
	// pileStore is the backend under piles, which a re-assembly shares (see
	// [SharedBase.ForReassembly]).
	pileStore piles.Store
	// leases is the advisory lease service (see [Leases]), built per
	// assembly like piles. Nil only for a NewFromCollaborators build.
	leases *lease.Service
	// leaseShared is the backend and hub under leases, which a re-assembly
	// shares. The backend is closed by Close, not by CloseAssembly.
	leaseShared leaseShared
	// records is the record service (see [Records]), nil when the schema
	// declares no record types. recordStore is its backend, which a
	// re-assembly shares.
	records     *records.Service
	recordStore records.Store
	// flowEngine runs flows.yaml (see [FlowEngine]). Nil when it declares
	// no flows.
	flowEngine *flowengine.Engine
	// flowEdits is the flow edit ceiling (see [FlowEdits]). Nil when no flow
	// declares outside_edits.
	flowEdits affordances.FlowEditCeiling
	// idpRoles stores the roles the IdP webhook asserted per subject (see
	// [IDPRoles]). A re-assembly shares it.
	idpRoles *idproles.Store
	// channels is the realtime channel store (see [Channels]). Stateless
	// over its backend, so every assembly builds its own.
	channels channels.Store
	// channelService is the channel service over channels (see
	// [ChannelService]), built per assembly so its access checks follow the
	// current ACL. Nil for a NewFromCollaborators build without
	// Collaborators.Channels.
	channelService *realtime.Service
	// realtimeLocal is the process-local state under channelService, which a
	// re-assembly shares.
	realtimeLocal *realtime.Local
	// channelHints is realtimeLocal's hint relay, shared with it; nil when
	// the backend has no hints. hintAttach is this assembly's endpoint on
	// it, detached when the assembly closes.
	channelHints *hintRelay
	hintAttach   *hintAttachment
	// dueWake is the session due-time wake under channelService and the
	// realtime worker, which a re-assembly shares.
	dueWake *realtime.DueWake
	// realtimeRecordsStop stops the realtime holder from checking reloads
	// against this assembly's channel store. Per-assembled.
	realtimeRecordsStop func()
	// realtimeWorker is the realtime background worker, built only for a
	// long-running process (WithBackgroundAutomationJobs). The host starts
	// it with RunRealtimeWorker; Close stops it. Per-assembled.
	realtimeWorker *realtimeWorker
	// flowWorker runs the flow engine's due rounds, built only for a
	// long-running process with flows. The host starts it with
	// RunFlowWorker; Close stops it. Per-assembled.
	flowWorker *flowWorker
	// comments is the commentary layer (internal/comments). Nil when the
	// metamodel declares no `comments:` block — the feature then does not
	// exist, and the data-entry app serves no comment routes.
	comments     *comments.Service
	scriptEngine *script.Engine
	// host is where writer runtimes read secrets and the AI and mail
	// settings; see [SharedBase.hostConfigFor].
	host         lua.HostConfig
	searchCloser io.Closer
	acl          acl.ACL
	// aclDeclarative is set when buildACL constructs a Declarative; nil
	// for NopACL, ReadOnlyACL, or when Declarative construction fails.
	aclDeclarative *acl.Declarative
	aclPolicy      *acl.Policy
	audit          audit.Audit
	// realtime is the base's realtime.yaml holder; see [Realtime].
	realtime *RealtimeConfig
	// mailStop drains and stops the mail worker. Per-assembled like gcStop,
	// and bounded by the outbox's drain timeout so it cannot hang shutdown.
	mailStop func()
	mail     *mailRuntime

	// gcStop terminates this store's data-migration GC sweep goroutine
	// (TKT-0C57FS). Per-assembled, torn down in Close like searchCloser.
	gcStop func()
	// reevaluateDataGate re-runs this store's gate; see ReevaluateDataGate.
	reevaluateDataGate func(context.Context) error
	// softDeleteStop stops the soft-delete GC ticker. It runs before the job
	// queue closes, so no tick enqueues into a closed queue.
	softDeleteStop func()
	// recordRetentionStop stops the record retention ticker.
	recordRetentionStop func()
	// versionSweep is the store's version-reconciliation sweep, nil on a
	// build or store without one. Per-assembled: started by finishAssembly,
	// stopped in stopBackgroundServices, so Close and CloseAssembly stop the
	// sweep their own Assemble started and no sibling's.
	versionSweep versionSweep
	// fieldReads applies field-level `visible:` policy to the unattended
	// and identity-bearing read paths (TKT-425426). Never nil after
	// construction: [visibility.NopRedactor] when no policy declares
	// affordance grants, so the no-policy path stays byte-identical.
	//
	// It is a FIELD, not an accessor, on purpose. Services sits at its
	// plimsoll max-exported-methods ceiling, and the underlying resolver
	// must be fully built before it is shared — [affordances.PolicyResolver.WithMachines]
	// is the one mutator on an otherwise-immutable value and is safe only
	// during single-threaded wiring. Constructing here, once, preserves that.
	fieldReads fieldReadPolicy

	// versionTags is the version tag writer (TKT-VO6VG9), built in
	// finishAssembly over entityManager. See [VersionTags].
	versionTags *entitymanager.VersionTags

	// proposing is the proposing side of a transport that writes through
	// entityManager, built in finishAssembly. Nil when proposals is empty; see [Proposals].
	proposing *Proposing
	// proposals is the proposal store and its rate limit, which a
	// re-assembly shares. Empty when the project has no place to keep them.
	proposals proposalsShared

	// attachRender backs rela.attach_render for the scripts these services
	// run (TKT-1TS55R), built in finishAssembly. See [SetAttachRenderer].
	attachRender *attachRenderHolder

	// llmActions carries the runner of background llm actions, installed by
	// the data-entry host; llmActionQueue is the queue they run on, nil when
	// these services run no background jobs. See [SetLLMActionRunner].
	llmActions     *llmActionHolder
	llmActionQueue jobs.Enqueuer
	// llmIdentity records and rebuilds who queued a background llm action.
	llmIdentity llmIdentity
	// attachFile backs rela.attach_file for the same scripts (TKT-36DHKH8),
	// built where attachRender is. See [SetAttachFiler].
	attachFile *attachFileHolder
	// detachFile backs rela.detach_file for the same scripts (TKT-M15XZBL),
	// built where attachRender is. See [SetFileDetacher].
	detachFile *detachFileHolder

	// tokens is the connector token broker, or why there is none
	// (TKT-01KZSO). See [Tokens].
	tokens tokenSetup

	// base is the SharedBase this Services was assembled from. Retained so a
	// host can build a successor base from the same Config (see
	// [Services.Base]). Nil for a NewFromCollaborators-built Services.
	base *SharedBase

	// onClose removes what [NewInMemory] created outside the store, such as
	// its temporary output directory. Close runs it last.
	//
	// Nil: accepted — nothing to remove.
	onClose func()

	// sqlAudit is the audit sink over the store's database, which replaces
	// Config.Audit on the database tiers. Shared along a reassembly chain and
	// closed by [Services.Close]. Nil on the fs and memory tiers.
	sqlAudit *sqlaudit.Sink

	closeOnce sync.Once
	closeErr  error
	// assemblyCloseOnce guards the per-assembly teardown so that a
	// CloseAssembly followed by a Close (the reload path's final shutdown)
	// stops the background services exactly once.
	assemblyCloseOnce sync.Once
}

// FS returns the filesystem that runtime state is written through. It is
// the project filesystem on most builds; [NewInMemory] sets it to a MemFS
// while operator config is still read from disk.
func (s *Services) FS() storage.FS { return s.fs }

// Paths returns the project context (root, metamodel path, etc.).
func (s *Services) Paths() *project.Context { return s.paths }

// Base returns the [SharedBase] this Services was assembled from, or nil when
// it was built by [NewFromCollaborators] (which takes pre-built collaborators
// and so has no base).
//
// Exposed for hosts that re-assemble: a schema hot-reload needs the base's
// [SharedBase.Config] to build a successor base against the same project
// inputs (TKT-NU247U).
func (s *Services) Base() *SharedBase { return s.base }

// Meta returns the loaded metamodel.
func (s *Services) Meta() *metamodel.Metamodel { return s.meta }

// Store returns the authoritative store.
func (s *Services) Store() store.Store { return s.store }

// Versions returns the content-versioning service, or nil on a build without
// versioning (fs/mem). Consumers must nil-check and bind the narrow sub-interface
// they use (history read, purge, …) rather than the umbrella.
func (s *Services) Versions() store.VersionService { return s.versions }

// Searcher returns the search service (a sentinel error-searcher when
// the search backend failed to construct).
func (s *Services) Searcher() search.Searcher { return s.searcher }

// VisibleSearcher returns the ACL-scoped search seam. Per-backend: the
// generic scope-filter wrapper on the fs/memory builds, the native
// SQL-composed implementation on the postgres build.
func (s *Services) VisibleSearcher() search.VisibleSearcher { return s.visibleSearcher }

// newUserState builds the next-action per-user state backend.
//
// Durable by default, over the same state.KV that already holds the
// scheduler's last-run timestamps and the document render cache — this state
// has exactly that character (persists between runs, not tracked source), so
// it gets the same seam and the same `.rela/` home rather than a second
// persistence mechanism beside it.
//
// Falls back to the in-memory backend if the KV is unavailable, and says so.
// Losing a snooze across a restart is a repeated suggestion, not lost data;
// refusing to boot over it would be the wrong trade. The warning matters
// because the degradation is otherwise invisible — the feature keeps working
// and just forgets.
//
// Still build-agnostic: a multi-process deployment wants the postgres backend
// (this one is last-writer-wins across processes), and that becomes a
// per-recipe choice when it lands.
func newUserState(st store.Store, kv state.KV) userstate.Store {
	// A store-native backend wins where one exists (postgres): it is the only
	// one safe for the multi-process deployment, where the KV document's
	// whole-file rewrite is last-writer-wins. Resolved by a build-tagged
	// helper, mirroring versionServiceFor — the fs/memory builds return nil
	// and neither know nor link the postgres implementation.
	if s := storeUserStateFor(st); s != nil {
		return s
	}
	if kv == nil {
		slog.Warn("next-action state: no state KV; snoozes and mutes will not survive a restart")
		return memuserstate.New()
	}
	s, err := kvuserstate.New(kv)
	if err != nil {
		slog.Warn("next-action state: falling back to in-memory", "error", err)
		return memuserstate.New()
	}
	return s
}

// UserState returns the next-action per-user state backend (snooze / mute /
// cooldown).
//
// Build-agnostic today: every build gets the in-memory backend, because this
// state is disposable — losing it costs a user one repeated suggestion, not
// data. When a durable backend lands it becomes a per-recipe choice like the
// store, and only the recipes change; this accessor and its consumers do not.
func (s *Services) UserState() userstate.Store { return s.userState }

// EntityManager returns the production write path.
//
// The concrete *[entitymanager.Manager], not an interface: it is the sole
// implementation, and handing out the concrete type lets each consumer
// declare its own narrow write interface at its call site (AGENTS.md
// "interfaces at the call site") and be satisfied structurally, with no
// wiring change here. It is also what lets internal/cli wrap it in
// [entitymanager.Recreator] for history restore.
func (s *Services) EntityManager() *entitymanager.Manager { return s.entityManager }

// ACL returns the authorization gate wired into entitymanager. Exposed
// so entry points (rela-server) can render operator warnings based on
// the active policy — e.g. "non-loopback bind without an acl.yaml" —
// without re-reading the file. The returned value is the exact ACL
// the Manager consults.
func (s *Services) ACL() acl.ACL { return s.acl }

// ACLPolicy returns the *acl.Policy parsed from acl.yaml, or nil when
// no policy file was present or the ACL was injected via [WithACL].
// Exposed so the data-entry server can build the policy-backed
// affordance resolver from the same policy the Manager authorizes
// against, without re-reading the file.
func (s *Services) ACLPolicy() *acl.Policy { return s.aclPolicy }

// ACLDeclarative returns the concrete *acl.Declarative when the wired
// ACL is one (the default when acl.yaml is present and parses); nil
// when ACL is NopACL or a test injected something else via [WithACL].
//
// Exposed so the affordance resolver can be built with the same
// Declarative the Manager uses — keeping the group expansion,
// containment, and Source attribution consistent across write authz
// and affordance verdicts. The field is set at construction time
// alongside `acl`; no runtime type assertion at the accessor.
func (s *Services) ACLDeclarative() *acl.Declarative { return s.aclDeclarative }

// Audit returns the audit sink wired into entitymanager. Exposed so
// httpapi handlers can emit `denied-write` rows for short-circuit
// rejections (affordance gates) that never reach the manager.
func (s *Services) Audit() audit.Audit { return s.audit }

// AuditLog returns the database audit log, for `rela audit`.
//
// Nil: returned on the fs and memory tiers, which keep JSONL files.
func (s *Services) AuditLog() *sqlaudit.Log {
	if s.sqlAudit == nil {
		return nil
	}
	return s.sqlAudit.Log()
}

// Tracer returns the graph-traversal service.
func (s *Services) Tracer() tracer.Tracer { return s.tracer }

// Validator returns the entity validator wired to the store + meta +
// Lua read deps.
func (s *Services) Validator() validator.Validator { return s.validator }

// Templater returns the entity/relation template service.
func (s *Services) Templater() templating.Templater { return s.templater }

// ScriptEngine returns the Lua script engine. Callers that need the
// engine's shared lua.Cache (for [lua.WithCache] when building runtimes
// directly) reach it via [script.Engine.LuaCache].
func (s *Services) ScriptEngine() *script.Engine { return s.scriptEngine }

// Config returns the project's data-entry config loader.
func (s *Services) Config() config.Loader { return s.cfgLoader }

// ProjectFiles returns the loader for the project's operator-authored files:
// app.yaml and the other root config, scripts/, actions/,
// validations/, custom/ and apps/. Unlike [Services.Config] it always reads
// the disk with os.Root containment, and on the sqlite build it also serves
// the files the project's database carries (FEAT-UP14BT).
func (s *Services) ProjectFiles() config.Loader {
	if s.base != nil {
		return s.base.cfg.projectFiles()
	}
	// A bundle built without SharedBase (tests) has no database config.
	root := ""
	if s.paths != nil {
		root = s.paths.Root
	}
	return rootfs.New(root)
}

// State returns the .rela cache-directory KV (or a sentinel error-KV
// when no cache dir is available).
func (s *Services) State() state.KV { return s.stateKV }

// MigState returns the per-store migration record: which migrations have run
// and the shape the content conforms to.
//
// Distinct from [Services.State] on purpose (TKT-XCJ0Y2). state.KV is
// node-local cache — the render cache, scheduler run stamps, user settings —
// and is gitignored on the filesystem tier. The migration record describes the
// CONTENT, so it has to travel with the content: a committed file in the
// project on fs, a row in the tenant's schema on postgres, a row in rela.db on
// sqlite.
func (s *Services) MigState() datamigration.StateStore { return s.migState }

// CalDAVAliases is the CalDAV<->rela resource alias service. Never nil: the
// service is always constructed (an empty table is the normal first-run state),
// so consumers need no nil check.
func (s *Services) CalDAVAliases() *caldavalias.Service { return s.caldavAliases }

// Comments returns the commentary service, or nil when the metamodel declares
// no enabled `comments:` block.
//
// Nil means the feature does not exist for this project: the data-entry app
// serves no comment routes and no storage is created. Callers must nil-check
// rather than assume a usable service.
func (s *Services) Comments() *comments.Service { return s.comments }

// LuaReadDeps materializes the read-only Lua capability bundle with
// UNRESTRICTED reads — the operator-trust-boundary wiring used by the CLI
// and the docs runtime, where whoever runs the binary already has the
// project files (RR-17DMC).
//
// Request-scoped and scheduled callers must use Services.luaReadDepsFor
// instead, which binds reads to an identity (DEC-O59WM4).
//
// Cheap to call; rebuild per-runtime so future metamodel reloads propagate.
func (s *Services) LuaReadDeps() lua.ReadDeps {
	root := ""
	if s.paths != nil {
		root = s.paths.Root
	}
	deps := lua.ReadDeps{
		VisibleReader: unrestrictedReader(s.store, s.worlds, historySchema(s.meta)),
		Tracer:        s.tracer,
		Searcher:      s.searcher,
		Meta:          s.meta,
		ProjectRoot:   root,
		Host:          s.host,
		World:         s.worlds.DefaultWorld(),
	}
	deps.Piles = pileReaderFor(s.piles)
	deps.RecordReads = luaRecordReads(s.records)
	deps.RoleHolders = roleHoldersFor(s)
	if s.base != nil {
		deps.Seams = s.base.luaSeams()
		deps.MailBranding = mailbrand.Source{Config: s.cfgLoader, KV: s.stateKV}
		if s.base.cfg.projectConfig != nil {
			deps.Files = s.base.cfg.projectConfig
		}
	}
	return deps
}

// LuaReadDepsFor materializes a read bundle whose reads are ACL-bound to
// whatever principal is on the ctx AT CALL TIME (DEC-O59WM4). Use it for
// every identity-bearing path: data-entry requests, automations/cascades
// (which run on the triggering user's ctx), and scheduled tasks (which run
// on their `system:*` principal).
//
// redactor supplies field-level verdicts. Callers that have an affordance
// resolver (data-entry) pass one; callers that do not may pass
// [visibility.NopRedactor], which yields row-gating without field
// redaction — weaker, but never wrong, and the row gate is the part that
// keeps whole entities out of a prompt.
//
// Identity is deliberately NOT captured here: the scheduler stamps its
// principal on the per-task ctx while the deps bundle is built separately,
// so binding an identity at construction would make that principal
// invisible. The wrapped reader resolves it per call.
//
// Falls back to unrestricted reads when no Declarative ACL is configured —
// that is the NopACL path, byte-identical to pre-ACL behavior, not a
// bypass. A construction failure does NOT: it REFUSES, via
// [visibility.DenyReader] / [visibility.DenyTracer] (RR-GKCZO5). See
// [scriptEntityReader] for why an unattended path must not degrade to the
// raw store.
func (s *Services) luaReadDepsFor(redactor visibility.FieldRedactor) lua.ReadDeps {
	deps := s.LuaReadDeps()
	deps.VisibleReader = scriptEntityReader(s.store, s.aclDeclarative, redactor, s.worlds, historySchema(s.meta))
	deps.Tracer = scriptTracer(s.tracer, s.store, s.aclDeclarative, redactor, s.worlds)
	return deps
}

// scriptEntityReader returns the read-out handle for a script runtime: ACL
// bound to the ctx principal when a Declarative policy exists, otherwise
// the raw store (the NopACL path — byte-identical to pre-ACL behavior, not
// a bypass).
//
// When a policy IS configured but the gate cannot be built, this REFUSES
// (returns [visibility.DenyReader]) rather than degrading to the raw store
// (RR-GKCZO5). These deps back unattended paths — automation cascades and
// scheduled tasks — where quietly reverting to full-graph reads means an
// unbounded, silent disclosure into whatever the job sends onward. An
// operator who configured a policy has stated intent; honoring it by
// failing loudly beats ignoring it by failing open.
func scriptEntityReader(
	st store.Store, d *acl.Declarative, redactor visibility.FieldRedactor, w worlds.Compiled,
	schema visibility.EntitySchema,
) lua.EntityReader {
	reader, _, _ := scriptReads(st, d, redactor, w, schema)
	return reader
}

// scriptEntityReaderFamily is the script read surface plus the entity-level
// read the MCP write tools ask before they name an id, and the batch header
// read MCP uses for neighbor titles. Every reader
// [scriptReads] returns implements it: [visibility.ScriptReader],
// [visibility.UnrestrictedReader] and [visibility.DenyReader].
type scriptEntityReaderFamily interface {
	lua.EntityReader
	Family(ctx context.Context, id string) (visibility.Family, bool, error)
	WriteTarget(ctx context.Context, addr string) (entity.Ref, error)
	ResolveHeaders(ctx context.Context, refs []entity.Ref) map[entity.Ref]visibility.ResolvedHeader
	ResolveHeadersErr(ctx context.Context, refs []entity.Ref) (map[entity.Ref]visibility.ResolvedHeader, error)
	CountEntities(ctx context.Context, q store.EntityQuery) (int, error)
	CountRelations(ctx context.Context, q store.RelationQuery) (int, error)
	MentionedBy(ctx context.Context, target, after string, limit int) (visibility.MentionPage, error)
	ListEntityPage(ctx context.Context, q visibility.PageQuery) (visibility.EntityPage, error)
}

// scriptReads returns the principal-bound script reader and the traversal gate
// that answers `related(...)` under the SAME tier: unrestricted reads get
// [relresolve.Ungated], policy reads get the ctx principal's gate, and a
// refused reader gets a gate that refuses too. Deriving both in one place is
// what keeps a validation rule's traversal from seeing more than its reads.
// The holder lookup realtime's inbox uses comes from the same place, on the
// same tier, for the same reason.
// w supplies the face order ([familiesOption]), so a Family lists faces in
// declaration order on every tier, and the default world bare ids resolve in.
func scriptReads(
	st store.Store, d *acl.Declarative, redactor visibility.FieldRedactor, w worlds.Compiled,
	schema visibility.EntitySchema,
) (scriptReader scriptEntityReaderFamily, traversalGate relresolve.Gate, holders *visibility.HolderLookup) {
	if d == nil {
		// Named, not bare: this is the NopACL path and the single largest
		// ungated read surface in the tree, so it must show up in
		// `grep -rn visibility.Unrestricted` like every other one
		// (TKT-1WV50C).
		unrestricted, err := visibility.NewUnrestrictedHolderLookup(st)
		if err != nil {
			slog.Error("appbuild: holder lookup unavailable; holder reads REFUSED", "err", err)
			unrestricted = visibility.NewRefusingHolderLookup()
		}
		return unrestrictedReader(st, w, schema), relresolve.Ungated, unrestricted
	}
	if redactor == nil {
		redactor = visibility.NopRedactor{}
	}
	refused := visibility.NewRefusingHolderLookup()
	gate, err := visibility.NewDeclarativeGate(d, w.DefaultWorld())
	if err != nil {
		slog.Error("appbuild: ACL gate unavailable; script reads REFUSED", "err", err)
		return visibility.DenyReader{}, refuseTraversal, refused
	}
	reader, err := visibility.NewPolicyReader(gate, redactor, st, familiesOption(w))
	if err != nil {
		slog.Error("appbuild: policy reader unavailable; script reads REFUSED", "err", err)
		return visibility.DenyReader{}, refuseTraversal, refused
	}
	sr, err := visibility.NewScriptReader(reader, st, gate)
	if err != nil {
		slog.Error("appbuild: script reader unavailable; script reads REFUSED", "err", err)
		return visibility.DenyReader{}, refuseTraversal, refused
	}
	sr = sr.WithWorld(visibility.WorldOf(w.DefaultWorld()))
	holders, err = visibility.NewHolderLookup(sr)
	if err != nil { // coverage-ignore: invariant: sr was built just above
		holders = refused
	}
	history := sr.WithHistory(versionServiceFor(st), versionTagReaderFor(st), schema)
	return history, gate.GateTraversal, holders
}

// refuseTraversal pairs with [visibility.DenyReader]: reads are refused, so
// traversals are too, as an error rather than "no match".
func refuseTraversal(context.Context, string, acl.TraversalHop) (*store.RelationPredicate, error) {
	return nil, fmt.Errorf("%w: script reads are refused", acl.ErrTraversalUnsupported)
}

// scriptTracer returns the traversal handle for a script runtime, wrapped
// in the visibility decorator when a Declarative policy exists. The trace
// bindings are identical either way — gating is entirely inside the
// decorator (hidden nodes pruned with their subtrees, paths through hidden
// intermediates withheld, titles falling back to IDs). w's default world
// selects a node's title face, as for the base tracer.
func scriptTracer(
	tr tracer.Tracer, st store.Store, d *acl.Declarative, redactor visibility.FieldRedactor, w worlds.Compiled,
) tracer.Tracer {
	if d == nil {
		return tr
	}
	if redactor == nil {
		redactor = visibility.NopRedactor{}
	}
	gate, err := visibility.NewDeclarativeGate(d, w.DefaultWorld())
	if err != nil {
		slog.Error("appbuild: ACL gate unavailable; traversal REFUSED", "err", err)
		return visibility.DenyTracer{}
	}
	res, err := visibility.NewResolver(gate, redactor, st, familiesOption(w))
	if err != nil {
		slog.Error("appbuild: resolver unavailable; traversal REFUSED", "err", err)
		return visibility.DenyTracer{}
	}
	gatable, ok := tr.(visibility.EdgeGatable)
	if !ok {
		slog.Error("appbuild: tracer cannot gate edges; traversal REFUSED", "tracer", fmt.Sprintf("%T", tr))
		return visibility.DenyTracer{}
	}
	vt, err := visibility.NewVisibleTracer(gatable, res, st, w.DefaultWorld())
	if err != nil {
		slog.Error("appbuild: visible tracer unavailable; traversal REFUSED", "err", err)
		return visibility.DenyTracer{}
	}
	return vt
}

// FieldGatedEntityManager returns the handle of s's entity manager whose
// caller-authored property writes honor acl.yaml's field grants
// ([entitymanager.FieldGated], TKT-0XL8MF). Hand it to a surface that writes
// for a principal and has no field check of its own, such as MCP on
// rela-server. A package function because Services is at its plimsoll cap.
//
// Nil: returned when s has no entity manager, as a read-only fixture does,
// so the result is what [Services.EntityManager] would have returned.
func FieldGatedEntityManager(s *Services) *entitymanager.Manager {
	if s.entityManager == nil {
		return nil
	}
	return entitymanager.FieldGated(s.entityManager)
}

// LuaWriteDeps materializes the read-write Lua capability bundle with
// UNRESTRICTED reads (see [Services.LuaReadDeps] for when that is right).
// EntityManager goes in as the concrete *entitymanager.Manager; the
// lua.WriteDeps.EntityManager field is narrower (lua.Mutator) and
// accepts any structural match.
func (s *Services) LuaWriteDeps() lua.WriteDeps {
	return lua.WriteDeps{
		ReadDeps:      s.LuaReadDeps(),
		EntityManager: s.entityManager,
		PileWriter:    pileWriterFor(s.piles),
		VersionTags:   ScriptVersionTags(s),
		OAuth:         ScriptOAuth(s),
		AttachRender:  s.attachRender,
		AttachFile:    s.attachFile,
		DetachFile:    s.detachFile,
		Records:       luaRecords(s.records),

		RefusalRecorder: NewRefusalAuditor(s.audit),
	}
}

// LuaWriteDepsFor is [Services.LuaWriteDeps] with ACL-bound reads — the
// scheduler's wiring (its per-task principal governs what the script can
// see; privilege comes from acl.yaml assignments, never from task config).
// Writes are unaffected: they continue through entitymanager's own ACL,
// with rela.bypass_acl as the sole escalation.
func (s *Services) luaWriteDepsFor(redactor visibility.FieldRedactor) lua.WriteDeps {
	return lua.WriteDeps{
		ReadDeps:      s.luaReadDepsFor(redactor),
		EntityManager: s.entityManager,
		PileWriter:    pileWriterFor(s.piles),
		VersionTags:   ScriptVersionTags(s),
		OAuth:         ScriptOAuth(s),
		AttachRender:  s.attachRender,
		AttachFile:    s.attachFile,
		DetachFile:    s.detachFile,
		Records:       luaRecords(s.records),

		RefusalRecorder: NewRefusalAuditor(s.audit),
	}
}

// GatedReads returns the read handles bound to whatever principal is on the
// ctx AT CALL TIME — the reader, the traversal handle, and a validator whose
// candidate set comes from that same gated reader.
//
// This is the read bundle for an identity-bearing, non-HTTP consumer. The MCP
// server is the caller: its handlers, resources, prompts and analyze
// surfaces all read through the returned reader, so gating is decided once
// here rather than per handler (DEC-ZBI39P).
//
// The validator matters as much as the reader. `Services.Validator()` is built
// over the RAW store, which is right for the unattended paths that own it —
// but a validation rule evaluated for a requester must not read rows the
// requester cannot see, or a hidden value reaches a violation message
// (TKT-3FL2S6). So this builds a second validator over the gated reader.
//
// Identity is deliberately NOT captured here: the wrapped handles resolve the
// ctx principal per call, so ONE bundle serves every request. Under NopACL
// (no acl.yaml) these are the raw store/tracer — byte-identical to pre-ACL
// behavior, not a bypass. A construction failure REFUSES via
// visibility.DenyReader / DenyTracer rather than degrading to raw reads
// (RR-GKCZO5).
//
// Gating is BOTH row-level and field-level (TKT-425426): the reader prunes
// entities the principal may not see, and redacts `visible:`-hidden ENTITY
// PROPERTY values on the ones it returns. The validator is built over that same
// reader, so a violation message cannot quote a value the requester cannot read
// (the field-level half of TKT-3FL2S6).
//
// SCOPE: field redaction covers entity properties only. Relation meta is NOT
// redacted here — [gatedGraphReader.GetRelation] returns the raw edge once both
// endpoints pass the row gate, and relation-level
// `visible:` grants (acl.RelationGrant.Visible, honored on the httpapi wire
// via affordances.RelationFieldVerdicts) are not consulted. Relations are gated
// at the ROW level on both endpoints; their properties are not. Do not read the
// paragraph above as covering them. Tracked as TKT-0RBFN0 (IB-review #1 on
// PR #1400), which also covers ListRelations: that path IS row-gated, but
// visibility.PolicyReader implements only FilterRelations, so a surviving edge
// still carries all of its meta.
func (s *Services) GatedReads() GatedReadBundle {
	reader, gate, _ := scriptReads(s.store, s.aclDeclarative, s.fieldReads, s.worlds, historySchema(s.meta))
	tr := scriptTracer(s.tracer, s.store, s.aclDeclarative, s.fieldReads, s.worlds)

	deps := s.LuaReadDeps()
	deps.VisibleReader = reader
	deps.Tracer = tr
	deps.Searcher = gatedSearcher(
		s.searcher, s.visibleSearcher, s.aclDeclarative, s.fieldReads, s.meta, s.worlds.DefaultWorld(),
	)

	b, err := relresolve.NewStoreBinder(s.meta, gate, s.store)
	if err != nil { // coverage-ignore: invariant: meta, gate and store are non-nil here
		panic(fmt.Sprintf("appbuild: GatedReads: %v", err))
	}
	rows, err := entityRowPicker(s.worlds, s.meta)
	if err != nil { // coverage-ignore: invariant: Services compiled these worlds from meta
		panic(fmt.Sprintf("appbuild: GatedReads: %v", err))
	}
	return GatedReadBundle{
		Reader: gatedGraphReader{
			rows: reader, raw: s.store, gateEndpoints: s.aclDeclarative != nil,
		},
		Tracer:     tr,
		Validator:  newValidator(reader, s.meta, deps, gate, s.store, rows),
		Searcher:   deps.Searcher,
		Traversals: b,
		Conditions: QueryConditions{meta: s.meta},
		LuaReads:   deps,
		Rebind:     rebindFor(s.aclDeclarative, servicesClock(s)),
		Rollups:    gatedRollups(s),
	}
}

// gatedRollups returns the roll-up reader of [Services.GatedReads]: related
// rows under the ctx principal's read query, fields under the same
// `visible:` scope the reader redacts with. Without a policy every row and
// field counts. A construction failure computes no roll-ups rather than
// ungated ones.
func gatedRollups(s *Services) *visibility.Rollups {
	set, err := rollup.Compile(s.meta)
	if err != nil { // coverage-ignore: assembly already compiled the same metamodel
		slog.Error("appbuild: roll-ups unavailable", "err", err)
		return nil
	}
	var rows visibility.ReadQueryProvider = visibility.AllowAllReadQueries{}
	if s.aclDeclarative != nil {
		gate, gErr := visibility.NewDeclarativeGate(s.aclDeclarative, s.worlds.DefaultWorld())
		if gErr != nil {
			slog.Error("appbuild: ACL gate unavailable; roll-ups REFUSED", "err", gErr)
			return nil
		}
		rows = gate
	}
	var fields visibility.FieldScoper = visibility.NopRedactor{}
	if s.fieldReads != nil {
		fields = s.fieldReads
	}
	r, err := visibility.NewRollups(set, s.store, rows, fields)
	if err != nil { // coverage-ignore: invariant: every argument is non-nil here
		slog.Error("appbuild: roll-ups unavailable", "err", err)
		return nil
	}
	if f := RecordRollups(s); f != nil {
		r = r.WithRecords(f, nil)
	}
	return r
}

// compileDerived compiles the computed properties of meta and checks its
// roll-ups. Read surfaces compile their own roll-up set from the same
// metamodel; this is the load-time check, so a bad roll-up fails the boot.
func compileDerived(meta *metamodel.Metamodel, now func() time.Time) (*computed.Set, error) {
	set, err := computed.CompileWithClock(meta, now)
	if err != nil {
		return nil, fmt.Errorf("compile computed properties: %w", err)
	}
	if _, rErr := rollup.Compile(meta); rErr != nil {
		return nil, fmt.Errorf("compile roll-up properties: %w", rErr)
	}
	return set, nil
}

// rebindFor returns the [GatedReadBundle.Rebind] for policy d: without a
// policy it binds no Request, with one it replaces any attached
// [acl.Request] by a fresh one for the ctx principal.
//
// Each call starts a new operation (an MCP tool call, a watch round), so it
// REPLACES the read time with clock() rather than keeping one already on
// ctx: a long-lived ctx must see the date advance.
//
// Nil: d accepted — a nil d means no policy is configured. clock rejected.
func rebindFor(d *acl.Declarative, clock func() time.Time) func(context.Context) (context.Context, error) {
	return func(ctx context.Context) (context.Context, error) {
		return acl.BindRequest(readtime.With(ctx, clock()), d)
	}
}

// GatedReadBundle is the result of [Services.GatedReads]: the read handles an
// identity-bearing consumer needs, each ACL-bound to the ctx principal at call
// time.
type GatedReadBundle struct {
	Reader    GatedGraphReader
	Tracer    tracer.Tracer
	Validator validator.Validator

	// Traversals answers `related(...)` under the same gate as Reader.
	Traversals *relresolve.Binder

	// Conditions lowers a query condition to a page filter for Reader,
	// which gates its traversals with the same gate as Traversals
	// (TKT-Z099FGY). MCP list_entities answers its filters this way only.
	Conditions QueryConditions

	// Searcher gates hits by the principal's read scope, drops hits that
	// matched only hidden properties, and clears the indexed title (see
	// [visibility.Searcher]). Take titles from Reader.
	Searcher search.Searcher

	// LuaReads is the Lua read bundle over the same gated reader, tracer and
	// searcher. It grants no capabilities and holds no elevated handle; a
	// writer runtime pairs it with an EntityManager.
	LuaReads lua.ReadDeps

	// Rebind returns ctx with read access resolved again for its principal:
	// an [acl.Request] attached upstream caches the principal's roles for
	// its lifetime, so a consumer that reads repeatedly over one long call
	// (the MCP watch tool) calls Rebind before each round of reads.
	Rebind func(context.Context) (context.Context, error)

	// Rollups computes roll-up properties under the same gate as Reader
	// (TKT-6I2OPG). Nil: accepted; a nil reader computes none.
	Rollups *visibility.Rollups
}

// gatedSearcher returns the search handle for an identity-bearing consumer.
// Under NopACL it is the raw searcher (byte-identical to pre-ACL behavior). A
// construction failure REFUSES via [visibility.DenySearcher] rather than
// degrading to raw hits (RR-GKCZO5).
func gatedSearcher(
	raw search.Searcher, vs search.VisibleSearcher, d *acl.Declarative,
	fields visibility.FieldScoper, meta *metamodel.Metamodel, world store.WorldScope,
) search.Searcher {
	if d == nil {
		return raw
	}
	gate, err := visibility.NewDeclarativeGate(d, world)
	if err != nil {
		slog.Error("appbuild: ACL gate unavailable; search REFUSED", "err", err)
		return visibility.DenySearcher{}
	}
	types := make([]string, 0, len(meta.Entities))
	for name := range meta.Entities {
		types = append(types, name)
	}
	gs, err := visibility.NewSearcher(vs, gate, fields, types)
	if err != nil {
		slog.Error("appbuild: gated searcher unavailable; search REFUSED", "err", err)
		return visibility.DenySearcher{}
	}
	return gs
}

// GatedGraphReader is the row-and-tally read surface returned by
// [Services.GatedReads]. Row reads and counts are ACL-gated — see
// [gatedGraphReader].
//
// Resolve takes an entity ADDRESS (`ID` or `ID@face`) and reads the face it
// names, or the face the reader's world resolves a bare id to. Family answers
// which faces of a bare id the caller may read, from headers only.
// ResolveHeaders answers both questions for a batch of addresses.
type GatedGraphReader interface {
	Resolve(ctx context.Context, addr string) (*entity.Entity, error)
	Family(ctx context.Context, id string) (visibility.Family, bool, error)
	// WriteTarget resolves addr to the one face a face-level write edits
	// ([visibility.Resolver.WriteTarget]).
	WriteTarget(ctx context.Context, addr string) (entity.Ref, error)
	ResolveHeaders(ctx context.Context, refs []entity.Ref) map[entity.Ref]visibility.ResolvedHeader
	ResolveHeadersErr(ctx context.Context, refs []entity.Ref) (map[entity.Ref]visibility.ResolvedHeader, error)
	ListEntities(ctx context.Context, q store.EntityQuery) iter.Seq2[*entity.Entity, error]
	// GetRelation reads the edge at k, tail included. It answers not-found
	// unless the caller may read both endpoints and, for a content edge, the
	// tail face itself.
	GetRelation(ctx context.Context, k entity.RelationKey) (*entity.Relation, error)
	ListRelations(ctx context.Context, q store.RelationQuery) iter.Seq2[*entity.Relation, error]
	ListRelationsStrict(ctx context.Context, q store.RelationQuery) iter.Seq2[*entity.Relation, error]
	CountEntities(ctx context.Context, q store.EntityQuery) (int, error)
	CountRelations(ctx context.Context, q store.RelationQuery) (int, error)
	// MentionedBy pages the readable entities whose body mentions target
	// ([visibility.Resolver.MentionedBy]).
	MentionedBy(ctx context.Context, target, after string, limit int) (visibility.MentionPage, error)
	// ListEntityPage reads one gated page of a type and its gated total
	// ([visibility.ScriptReader.ListEntityPage]).
	ListEntityPage(ctx context.Context, q visibility.PageQuery) (visibility.EntityPage, error)
}

// gatedGraphReader composes the ACL-gated row reader with the raw store for
// the one operation the gated reader does not provide.
//
// The split is deliberate:
//
//   - Resolve / ListEntities / ListRelations go through `rows`, so a hidden
//     entity is absent and a hidden edge is not listed.
//   - CountEntities / CountRelations go through `rows` too, so a count is the
//     length of the list it summarizes (TKT-QZTROQ). A count over the raw
//     store told a caller how many rows exist of a type it may not read, and
//     how many rows of a readable type are hidden from it.
//   - GetRelation answers not-found unless both endpoints have a readable
//     face ([visibility.Resolver.Family]), then reads the raw store. An edge
//     at the zero tail is entity level, so the family check is the whole gate
//     for it (RR-2IK76Z); a content edge belongs to its tail face, so that
//     face must itself be readable (TKT-KQXVF7). Holding two ids is not the same as being
//     allowed to read them: without the endpoint check, a caller could learn
//     that a hidden entity exists and is linked (TKT-4QSZ8Y). The edge's meta
//     VALUES are not redacted: relations carry no field-level redaction on
//     this path today (see docs/acl-security.md and TKT-0RBFN0).
//
// If either judgement changes, this is the one type to fix.
type gatedGraphReader struct {
	rows scriptEntityReaderFamily
	raw  store.Store

	// gateEndpoints requires both endpoints of a GetRelation to be readable.
	// Off under NopACL, where every entity is readable and a dangling edge
	// must stay readable as before.
	gateEndpoints bool
}

func (g gatedGraphReader) Resolve(ctx context.Context, addr string) (*entity.Entity, error) {
	return g.rows.GetAddress(ctx, addr)
}

func (g gatedGraphReader) Family(ctx context.Context, id string) (visibility.Family, bool, error) {
	return g.rows.Family(ctx, id)
}

func (g gatedGraphReader) WriteTarget(ctx context.Context, addr string) (entity.Ref, error) {
	return g.rows.WriteTarget(ctx, addr)
}

func (g gatedGraphReader) ResolveHeaders(
	ctx context.Context, refs []entity.Ref,
) map[entity.Ref]visibility.ResolvedHeader {
	return g.rows.ResolveHeaders(ctx, refs)
}

func (g gatedGraphReader) ResolveHeadersErr(
	ctx context.Context, refs []entity.Ref,
) (map[entity.Ref]visibility.ResolvedHeader, error) {
	return g.rows.ResolveHeadersErr(ctx, refs)
}

func (g gatedGraphReader) ListEntities(
	ctx context.Context, q store.EntityQuery,
) iter.Seq2[*entity.Entity, error] {
	return g.rows.ListEntities(ctx, q)
}

func (g gatedGraphReader) ListRelations(
	ctx context.Context, q store.RelationQuery,
) iter.Seq2[*entity.Relation, error] {
	return g.rows.ListRelations(ctx, q)
}

// ListEntityHeaders forwards to the gated row reader's header path, so a
// subject scan (cardinality analysis) reads no entity bodies.
func (g gatedGraphReader) ListEntityHeaders(
	ctx context.Context, q store.EntityQuery,
) iter.Seq2[store.EntityHeader, error] {
	return store.ListEntityHeaders(ctx, g.rows, q)
}

func (g gatedGraphReader) MentionedBy(
	ctx context.Context, target, after string, limit int,
) (visibility.MentionPage, error) {
	return g.rows.MentionedBy(ctx, target, after, limit)
}

func (g gatedGraphReader) ListEntityPage(
	ctx context.Context, q visibility.PageQuery,
) (visibility.EntityPage, error) {
	return g.rows.ListEntityPage(ctx, q)
}

func (g gatedGraphReader) ListRelationsStrict(
	ctx context.Context, q store.RelationQuery,
) iter.Seq2[*entity.Relation, error] {
	return g.rows.ListRelationsStrict(ctx, q)
}

func (g gatedGraphReader) GetRelation(
	ctx context.Context, k entity.RelationKey,
) (*entity.Relation, error) {
	if g.gateEndpoints && (!g.tailReadable(ctx, k.Tail()) || !g.familyReadable(ctx, k.To)) {
		return nil, store.ErrNotFound
	}
	return g.raw.GetRelation(ctx, k)
}

// tailReadable reports whether the caller may read an edge's tail. The zero
// face is an identity-scoped edge, which is entity level, so any readable
// face admits it. A named face must itself be readable, since a
// content-scoped edge belongs to its tail face.
func (g gatedGraphReader) tailReadable(ctx context.Context, tail entity.Ref) bool {
	faces, ok := g.readableFaces(ctx, tail.ID)
	return ok && (tail.Face.IsImplicit() || slices.Contains(faces, tail.Face))
}

// familyReadable reports whether the caller may read any face of id. A head
// is entity level, so this is its whole gate.
func (g gatedGraphReader) familyReadable(ctx context.Context, id string) bool {
	_, ok := g.readableFaces(ctx, id)
	return ok
}

// readableFaces returns the faces of id the caller may read, and false when
// there are none. A gate failure is logged and hides, like every other gated
// read.
func (g gatedGraphReader) readableFaces(ctx context.Context, id string) ([]entity.Face, bool) {
	fam, ok, err := g.rows.Family(ctx, id)
	if err != nil {
		slog.Warn("appbuild: relation endpoint gate failed; answering not-found", "id", id, "err", err)
		return nil, false
	}
	return fam.Faces, ok
}

func (g gatedGraphReader) CountEntities(ctx context.Context, q store.EntityQuery) (int, error) {
	return g.rows.CountEntities(ctx, q)
}

func (g gatedGraphReader) CountRelations(ctx context.Context, q store.RelationQuery) (int, error) {
	return g.rows.CountRelations(ctx, q)
}

// Collaborators bundles the fully-built dependencies of a [Services]
// instance. Exposed so external test fixtures (`appbuildtest`) and
// alternative composition roots can assemble a Services without
// poking at unexported fields. Production callers go through [New] /
// [Discover] instead.
//
// The fields from FS to Searcher and from EntityManager to Audit are
// required, and [NewFromCollaborators] rejects a nil one. The other
// fields are optional; each states its own Nil contract.
type Collaborators struct {
	FS       storage.FS
	Paths    *project.Context
	Meta     *metamodel.Metamodel
	Store    store.Store
	Searcher search.Searcher
	// VisibleSearcher may be nil: the constructor then derives the
	// generic search.NewVisible(Searcher, Store) wrapper, which is the
	// correct implementation for every in-process store. Only wire it
	// explicitly to exercise a native implementation.
	VisibleSearcher search.VisibleSearcher
	EntityManager   *entitymanager.Manager
	Tracer          tracer.Tracer
	Validator       validator.Validator
	Templater       templating.Templater
	CfgLoader       config.Loader
	StateKV         state.KV
	ScriptEngine    *script.Engine
	ACL             acl.ACL
	Audit           audit.Audit

	// Declarative is the optional concrete *acl.Declarative the test
	// is wiring. When non-nil, [Services.ACLDeclarative] returns it;
	// the affordance resolver path then composes against the same
	// resolver the write path uses (RR-FGJR). When nil — typical when
	// ACL is [acl.NopACL] or [acl.ReadOnlyACL] —
	// [Services.ACLDeclarative] returns nil and the httpapi
	// resolver selector falls through to [NopFieldVerdictResolver].
	//
	// If you set Declarative, ACL must reference the same value
	// (typically ACL == Declarative). The constructor enforces this.
	Declarative *acl.Declarative

	// SearchCloser closes the search backend.
	// Nil: accepted; the backend owns no closable resource.
	SearchCloser io.Closer

	// Comments is the commentary service [Services.Comments] returns.
	// Nil: accepted — commenting disabled, as in production when the
	// metamodel declares no comments.
	Comments *comments.Service

	// Channels makes [ChannelService] return a channel service built the
	// way assembly builds it, over the channel store and realtime config
	// it names.
	// Nil: accepted — no channel service, as without a channel store.
	Channels *ChannelCollaborators

	// Piles is the backend under [Services.Piles], so a test can seed the
	// store the app reads on every build tag.
	// Nil: accepted — the backend that assembly would choose for Store.
	Piles piles.Store
}

// ChannelCollaborators are the inputs of the channel service a Services
// built by [NewFromCollaborators] offers. Both fields are required.
type ChannelCollaborators struct {
	Store  channels.Store
	Config realtime.ConfigSource
	// Local is the process-local channel state. Nil: a new one on the
	// real clock.
	Local *realtime.Local
	// Outputs writes session outputs. Nil: accepted — collaborators carry
	// no entity manager, so no session output is written.
	Outputs realtime.OutputWriter
}

// collaboratorVisibleSearcher returns c.VisibleSearcher, or one derived
// from c.Searcher and c.Store when it is unset.
func collaboratorVisibleSearcher(c Collaborators) (search.VisibleSearcher, error) {
	if c.VisibleSearcher != nil {
		return c.VisibleSearcher, nil
	}
	v, err := search.NewVisible(c.Searcher, c.Store)
	// coverage-ignore-start: defensive: NewVisible only errors on nil Searcher/Store or a Store that isn't an
	// EntityReader; NewFromCollaborators validates c.Searcher/c.Store non-nil first and every store.Store is an
	// EntityReader
	if err != nil {
		return nil, fmt.Errorf("appbuild.NewFromCollaborators: derive VisibleSearcher: %w", err)
	}
	// coverage-ignore-end
	return v, nil
}

// NewFromCollaborators assembles a [Services] from pre-built
// collaborators. Used by external test packages that want to swap
// individual collaborators (e.g. inject a fake store) without going
// through the full production wiring of [New].
//
// Returns an error when any required field is nil. See [Collaborators]
// for the contract.
func NewFromCollaborators(c Collaborators) (*Services, error) {
	if c.FS == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: FS is required")
	}
	if c.Paths == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: Paths is required")
	}
	if c.Meta == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: Meta is required")
	}
	if c.Store == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: Store is required")
	}
	if c.Searcher == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: Searcher is required")
	}
	if c.EntityManager == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: EntityManager is required")
	}
	if c.Tracer == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: Tracer is required")
	}
	if c.Validator == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: Validator is required")
	}
	if c.Templater == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: Templater is required")
	}
	if c.CfgLoader == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: CfgLoader is required")
	}
	if c.StateKV == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: StateKV is required")
	}
	if c.ScriptEngine == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: ScriptEngine is required")
	}
	if c.ACL == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: ACL is required")
	}
	if c.Audit == nil {
		return nil, errors.New("appbuild.NewFromCollaborators: Audit is required (use audit.Nop{} to opt out)")
	}
	if c.Declarative != nil && c.ACL != acl.ACL(c.Declarative) {
		return nil, errors.New("appbuild.NewFromCollaborators: when Declarative is set, ACL must reference the same value")
	}
	visible, err := collaboratorVisibleSearcher(c)
	if err != nil {
		return nil, err
	}
	// Compile worlds from the supplied metamodel so this construction path
	// offers the same world surface as the base-assembly path. A failure
	// here is a metamodel error and must surface, not silently yield a
	// Services whose WorldSurface always 404s.
	compiledWorlds, err := worlds.Compile(c.Meta)
	if err != nil {
		return nil, fmt.Errorf("appbuild.NewFromCollaborators: compile worlds: %w", err)
	}
	fields, err := buildFieldPolicy(c.Meta, c.Store, c.Declarative, nil)
	if err != nil {
		return nil, fmt.Errorf("appbuild.NewFromCollaborators: %w", err)
	}
	refs, err := collaboratorRefHolders(c, fields.redactor, compiledWorlds)
	if err != nil {
		return nil, fmt.Errorf("appbuild.NewFromCollaborators: %w", err)
	}
	s := &Services{
		fs:              c.FS,
		paths:           c.Paths,
		meta:            c.Meta,
		worlds:          compiledWorlds,
		store:           c.Store,
		searcher:        c.Searcher,
		visibleSearcher: visible,
		userState:       newUserState(c.Store, c.StateKV),
		entityManager:   c.EntityManager,
		tracer:          c.Tracer,
		validator:       c.Validator,
		templater:       c.Templater,
		cfgLoader:       c.CfgLoader,
		stateKV:         c.StateKV,
		// This construction path has no project directory to commit a file
		// into, so the migration record is in-memory. Callers that need a
		// durable one build Services through New/Discover.
		migState:       memmigstate.New(),
		scriptEngine:   c.ScriptEngine,
		searchCloser:   c.SearchCloser,
		acl:            c.ACL,
		aclDeclarative: c.Declarative,
		aclPolicy:      c.Declarative.Policy(),
		audit:          c.Audit,
		fieldReads:     fields.redactor,
		comments:       c.Comments,
		piles:          refs.piles,
		pileStore:      refs.pileStore,
		leases:         refs.leases,
		leaseShared:    refs.leaseShared,
		caldavAliases:  refs.aliases,
		channels:       refs.channels,
		channelService: refs.channelService,
		realtimeLocal:  refs.realtimeLocal,
		dueWake:        refs.dueWake,
	}
	newScriptHolders(s)
	return s, nil
}

// newScriptHolders installs the empty holders the data-entry host fills in
// later: the rela.attach_render, rela.attach_file and rela.detach_file
// backends and the background llm action runner.
func newScriptHolders(s *Services) {
	s.attachRender = &attachRenderHolder{}
	s.attachFile = &attachFileHolder{}
	s.detachFile = &detachFileHolder{}
	s.llmActions = &llmActionHolder{}
}

// collaboratorRefs are the services [NewFromCollaborators] builds itself.
type collaboratorRefs struct {
	piles          *piles.Service
	pileStore      piles.Store
	aliases        *caldavalias.Service
	leases         *lease.Service
	leaseShared    leaseShared
	channels       channels.Store
	channelService *realtime.Service
	realtimeLocal  *realtime.Local
	dueWake        *realtime.DueWake
}

// collaboratorRefHolders builds the piles service, the CalDAV alias table,
// the lease service and, when c.Channels is set, the channel service the way
// assembly builds them, so a Services assembled from collaborators offers
// them as a deployment's does.
func collaboratorRefHolders(
	c Collaborators, redactor visibility.FieldRedactor, w worlds.Compiled,
) (collaboratorRefs, error) {
	var refs collaboratorRefs
	var err error
	if refs.pileStore = c.Piles; refs.pileStore == nil {
		if refs.pileStore, err = pileBackend(c.FS, c.Paths, c.Store); err != nil {
			return refs, fmt.Errorf("piles backend: %w", err)
		}
	}
	if refs.piles, err = newPilesService(refs.pileStore, c.Meta, c.Declarative, redactor, c.Store, w); err != nil {
		return refs, fmt.Errorf("piles: %w", err)
	}
	if _, refs.aliases, err = buildStateAndAliases(c.FS, c.Paths, c.StateKV); err != nil {
		return refs, fmt.Errorf("caldav aliases: %w", err)
	}
	refs.leases, refs.leaseShared, err = buildLeases(
		c.FS, c.Paths, w, c.Store, leaseShared{}, c.Declarative, redactor, c.ACL, lease.SystemClock{})
	if err != nil {
		return refs, fmt.Errorf("leases: %w", err)
	}
	if ch := c.Channels; ch != nil {
		if ch.Store == nil || ch.Config == nil {
			return refs, errors.New("channels: Store and Config are required")
		}
		refs.channels = ch.Store
		refs.dueWake = realtime.NewDueWake()
		var outputs realtime.OutputWriter = realtime.NoOutputs{}
		if ch.Outputs != nil {
			outputs = ch.Outputs
		}
		refs.channelService, refs.realtimeLocal, err = newRealtimeService(realtimeInputs{
			meta: c.Meta, worlds: w, config: ch.Config, store: c.Store, channels: ch.Store, local: ch.Local,
			dueWake:     refs.dueWake,
			declarative: c.Declarative, redactor: redactor, writes: c.ACL,
			// Collaborators carry no entity manager, so nothing promotes.
			promoter: realtime.NoPromoter{}, outputs: outputs,
			files: newChannelFileChecker(c.Meta, nil, c.Audit),
		})
		if err != nil {
			return refs, fmt.Errorf("channels: %w", err)
		}
	}
	return refs, nil
}

// fieldReadPolicy is the field-level read policy as appbuild hands it out:
// per-entity redaction for the readers, and its search form for the gated
// searcher. Both answer from the same `visible:` grants, so one value serves
// both and they cannot drift. It is also the field half of the element
// range read ([visibility.ElementPolicy]). [visibility.PolicyRedactor] and
// [visibility.NopRedactor] implement it.
type fieldReadPolicy interface {
	visibility.FieldRedactor
	visibility.FieldScoper
	RelationMetaGated(relType string) bool
}

// buildFieldPolicy constructs the field-level `visible:` policy shared by
// every appbuild-wired read path (TKT-0XL8MF). Before this existed, appbuild
// could not build an affordance resolver at all, so the unattended and
// identity-bearing paths were ROW-gated only and every property of a readable
// entity came through — including ones a human with the same role sees
// redacted in the UI.
//
// Returns [visibility.NopRedactor] (hide nothing) when no policy is wired or
// the policy declares no affordance grants. Those are ordinary configurations
// — NopACL, or an acl.yaml with only row rules — not failures, and the
// no-policy path must stay byte-identical to pre-ACL behavior.
//
// A policy that DOES declare grants but fails to compile is an error, not a
// fallback: it is returned to the caller, which aborts construction. Degrading
// to NopRedactor there would silently serve unredacted properties to an
// operator who had asked for redaction — the fail-open this whole path exists
// to prevent (RR-GKCZO5).
//
// It is the redactor half of [buildFieldPolicy], for callers with no use
// for the write gate.
func buildFieldRedactor(
	meta *metamodel.Metamodel, st store.Store, d *acl.Declarative,
) (fieldReadPolicy, error) {
	fp, err := buildFieldPolicy(meta, st, d, nil)
	if err != nil {
		return nil, err
	}
	return fp.redactor, nil
}

// fieldPolicy is the field-level half of acl.yaml: the read-side redactor
// and the write-side gate, both answered by one resolver, and the flow edit
// ceiling that resolver applies (nil for none).
type fieldPolicy struct {
	redactor  fieldReadPolicy
	gate      entitymanager.FieldWriteGate
	flowEdits affordances.FlowEditCeiling
}

// buildFieldPolicy builds the field redactor and the field write gate
// (TKT-0XL8MF) over ONE resolver, built to completion (WithMachines
// included) before either escapes; that keeps its "safe for concurrent use
// after construction" guarantee true. The permissive and failure cases are
// those of [buildFieldRedactor]: no field grants gives NopRedactor and
// AllowAllFieldGate, and a policy that fails to compile is an error, never a
// permissive fallback.
//
// ceiling is the flow edit ceiling (TKT-XI7IDBS), nil for none. It narrows
// the write gate only, so a policy with a ceiling and no field grants gets
// the gate and NopRedactor. A ceiling needs the acl.yaml policy; flowcfg
// refuses outside_edits without one, and a nil d with a ceiling is an error.
func buildFieldPolicy(
	meta *metamodel.Metamodel, st store.Store, d *acl.Declarative, ceiling affordances.FlowEditCeiling,
) (fieldPolicy, error) {
	permissive := fieldPolicy{redactor: visibility.NopRedactor{}, gate: entitymanager.AllowAllFieldGate{}}
	if d == nil {
		if ceiling != nil {
			return fieldPolicy{}, errors.New("appbuild: flows.yaml outside_edits needs the acl.yaml policy")
		}
		return permissive, nil
	}
	// Read the policy through Declarative, never a second channel — the two
	// must not drift (RR-WTLD).
	policy := d.Policy()
	grants := policy != nil && policy.HasAffordanceGrants()
	if !grants && ceiling == nil {
		return permissive, nil
	}

	opts := []affordances.Option{affordances.WithTraversals(ungatedBinder(meta, st))}
	if ceiling != nil {
		opts = append(opts, affordances.WithFlowEdits(ceiling))
	}
	resolver, err := affordances.New(meta, storeRelationLookup{st: st}, d, opts...)
	if err != nil {
		return fieldPolicy{}, fmt.Errorf("appbuild: compiling acl.yaml affordance predicates: %w", err)
	}
	machines, err := CompileHeadlessFlows(meta, st)
	if err != nil {
		return fieldPolicy{}, fmt.Errorf("appbuild: compiling state machines: %w", err)
	}
	resolver.WithMachines(machines)

	var redactor fieldReadPolicy = visibility.NopRedactor{}
	if grants {
		if redactor, err = visibility.NewPolicyRedactor(resolver); err != nil {
			return fieldPolicy{}, fmt.Errorf("appbuild: build field redactor: %w", err)
		}
	}
	gate, err := affordances.NewWriteGate(resolver)
	if err != nil {
		return fieldPolicy{}, fmt.Errorf("appbuild: build field write gate: %w", err)
	}
	return fieldPolicy{redactor: redactor, gate: gate, flowEdits: ceiling}, nil
}

// BuildFieldWriteGate builds the field write gate buildFieldPolicy builds
// for production, without a flow edit ceiling. It is for test fixtures only
// (BUG-VUNO11): production builds the gate in assemble, with the flows.yaml
// outside_edits ceiling, and a production caller of this function would
// silently drop that ceiling. resolvedACL is type-asserted like
// [BuildTransitionWiring]'s, so the gate follows the same input as the
// transition guard.
//
// Nil: accepted. A nil or non-Declarative ACL yields AllowAllFieldGate, as
// production does without acl.yaml.
func BuildFieldWriteGate(
	meta *metamodel.Metamodel, st store.Store, resolvedACL acl.ACL,
) (entitymanager.FieldWriteGate, error) {
	declarative, _ := resolvedACL.(*acl.Declarative)
	fp, err := buildFieldPolicy(meta, st, declarative, nil)
	if err != nil {
		return nil, err
	}
	return fp.gate, nil
}

// buildAutomation wires the trigger engine + cascade runner from the
// flows.yaml rules. Returns (nil, nil, nil) when there are no rules — Manager treats that as "automation disabled".
//
// A condition's `related(...)` is answered ungated from st: an automation is
// system policy, so what it sees must not depend on who made the write.
// personType is acl.yaml's user_entity_type, or empty; notify recipients
// found without a property must be of that type.
func buildAutomation(
	meta *metamodel.Metamodel, rules []triggers.Rule, st store.Store,
	bg autocascade.BackgroundScripts, pusher autocascade.PilePusher,
	now func() time.Time, personType string,
) (*triggers.Engine, *autocascade.Runner, error) {
	if len(rules) == 0 {
		return nil, nil, nil
	}
	traversals, err := relresolve.NewStoreBinder(meta, relresolve.Ungated, store.ReadsView(st))
	if err != nil {
		return nil, nil, fmt.Errorf("build automation engine: %w", err)
	}
	autoEngine, err := triggers.New(meta, rules,
		triggers.WithTraversals(traversals), triggers.WithClock(now), triggers.WithPersonType(personType))
	if err != nil {
		return nil, nil, fmt.Errorf("flows.yaml: triggers: %w", err)
	}
	cascadeRunner, err := autocascade.New(autocascade.Deps{
		Engine: autoEngine, Background: bg, Piles: pusher, Recipients: notifyRecipients{st: st},
	})
	// coverage-ignore-start: defensive: autocascade.New only errors on a nil Engine; autoEngine is freshly built by
	// triggers.New just
	// above and is never nil
	if err != nil {
		return nil, nil, fmt.Errorf("build autocascade runner: %w", err)
	}
	// coverage-ignore-end
	return autoEngine, cascadeRunner, nil
}

// Option configures construction of a [Services] bundle. Options are
// optional; production callers typically pass none. Used by entry
// points that need to swap a focused collaborator at startup —
// today, `rela-server --read-only` injects [acl.ReadOnlyACL] via
// [WithACL].
type Option func(*options)

type options struct {
	acl acl.ACL

	// databaseURL, when non-empty, supplies the DSN that [Discover] would
	// otherwise read from the environment. Consumed by [Discover] only:
	// [New] takes the DSN from [Config.DatabaseURL], because a caller
	// building a Config already decides where the data lives.
	databaseURL string

	// memorySearch skips the on-disk search index; see [WithInMemorySearch].
	memorySearch bool

	// hostConfig builds where secrets and the AI and mail settings come
	// from, given the assembled store's state. Nil means the project's .rela
	// directory.
	hostConfig func(state.KV) (HostConfig, error)

	// withheld, when non-empty, withholds ai.yaml and the secrets of the
	// host config; see [WithWithheldHostConfig].
	withheld string

	// serverAI is the server-wide ai.yaml read when the project has none;
	// see [WithServerAIConfig].
	serverAI serverAIConfig

	// backgroundAutomationJobs runs `background: true` automation actions
	// on the job queue instead of in the foreground.
	backgroundAutomationJobs bool

	// tokenStore builds where connector refresh tokens live; see
	// [WithTokenStore]. Nil means a sealed store on the database backends
	// and none elsewhere.
	tokenStore func(HostConfig) (tokenstore.Store, error)

	// realtimeFallback is the predecessor whose realtime config a schema
	// reload keeps when realtime.yaml no longer loads; see
	// [WithRealtimeFallback].
	realtimeFallback *Services

	// seams replace the clock, mail transport, HTTP client, AI provider and
	// write_file directory; see [WithClock] and its siblings.
	seams seams

	// policyAmendment edits the policy parsed from acl.yaml; see
	// [WithPolicyAmendment].
	policyAmendment func(*acl.Policy) error
}

// WithBackgroundAutomationJobs runs `background: true` automation actions
// on the job queue (TKT-2Q4UFI). Only a long-lived process may set it: a
// one-shot command exits before its queue runs the job, so without this
// option the action runs in the foreground, right after the save.
func WithBackgroundAutomationJobs() Option {
	return func(o *options) { o.backgroundAutomationJobs = true }
}

// HostConfig is where a project's secrets and AI and mail settings come
// from. It is lua.HostConfig, restated so a caller of [WithHostConfig] need
// not import the Lua runtime.
type HostConfig interface {
	File(name string) ([]byte, error)
	Secrets(scriptPath string) (map[string]string, error)
	Path() string
}

// WithInMemorySearch builds the search index in memory instead of opening
// the project's on-disk index. rela-server uses it when it rebuilds its
// services after a Configure save: the services still serving hold the
// on-disk index's lock, so opening it would wait for a timeout and then fall
// back to memory anyway.
//
// Ignored by builds whose search backend is not bleve.
func WithInMemorySearch() Option {
	return func(o *options) { o.memorySearch = true }
}

// WithACL overrides the auto-loaded ACL with the supplied
// implementation. Default behavior (no option) is to load `acl.yaml`
// from the project root via [acl.LoadPolicy]; on `os.ErrNotExist`
// the default falls back to [acl.NopACL] (allow-all). WithACL is
// how `rela-server --read-only` injects [acl.ReadOnlyACL]: the
// option always wins, even when an `acl.yaml` is present, so the
// flag is an unconditional override.
//
// Tests should prefer NewForTest + WithTestACL over driving this
// path directly.
func WithACL(a acl.ACL) Option {
	return func(o *options) { o.acl = a }
}

// WithDatabaseURL supplies the PostgreSQL DSN explicitly, instead of letting
// [Discover] read it from $RELA_DATABASE_URL. The option always wins over the
// environment, so a caller that knows where a project's data lives never has to
// mutate process state to say so.
//
// This exists so that *which database a project uses* is an argument rather than
// an ambient property. Two [Services] can then be constructed in one process
// against different databases — impossible via the environment, which is global
// and shared. `rela-desktop` already builds a fresh bundle per project switch,
// and a future multi-tenant server resolves a DSN per tenant.
//
// The invariant this must not break: a DSN carries a password, so it must never
// reach a command line. Passing one here in Go code is fine — sourcing it from a
// flag is not. See [Config.DatabaseURL].
//
// Ignored by the FS and memory builds, which have no DSN.
func WithDatabaseURL(dsn string) Option {
	return func(o *options) { o.databaseURL = dsn }
}

// WithHostConfig replaces the .rela directory as the source of secrets and
// the AI and mail settings. build runs once per assembled store, with that
// store's state, so a source may keep settings in the project's database.
// The desktop uses it to read secrets from the OS keychain.
func WithHostConfig(build func(state.KV) (HostConfig, error)) Option {
	return func(o *options) { o.hostConfig = build }
}

// WithWithheldHostConfig withholds the host's ai.yaml and secrets from the
// project, for a host that serves many projects with one .rela directory
// (tenant mode). Lua runtimes, flows and the token broker built from these
// services then see [lua.ErrHostConfigWithheld] with reason, so ai.* and
// rela.secrets fail with that reason instead of reading the operator's
// credentials. mail.yaml and the mail outbox stay served: mail is the
// host's transport, and its SMTP password stays with it.
//
// Empty: ignored — the host config is shared as usual.
func WithWithheldHostConfig(reason string) Option {
	return func(o *options) { o.withheld = reason }
}

// resolveDatabaseURL decides which DSN [Discover] hands to [New]: an explicit
// [WithDatabaseURL] wins, otherwise $RELA_DATABASE_URL. getenv is injected so
// the precedence is testable without mutating process environment — which is
// itself the ambient-state problem this seam removes.
//
// Split out of Discover because on the FS and memory builds the resolved DSN is
// never consumed, so a test could not otherwise distinguish "option honored"
// from "option ignored" without a live PostgreSQL.
func resolveDatabaseURL(opts []Option, getenv func(string) string) string {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	if o.databaseURL != "" {
		return o.databaseURL
	}
	return getenv("RELA_DATABASE_URL")
}

// resolveObjectStorage reads the object storage configuration through
// getenv. It returns nil when $RELA_S3_BUCKET is unset.
func resolveObjectStorage(getenv func(string) string) (*s3cfg.Config, error) {
	cfg, ok, err := s3cfg.FromEnv(getenv)
	if err != nil || !ok {
		return nil, err
	}
	return &cfg, nil
}

// loadACLPolicy reads `acl.yaml` from projectRoot and returns the
// parsed [*acl.Policy], or (nil, nil) when the file is genuinely
// missing (in which case the caller falls back to NopACL — no policy
// declared, no access control desired).
//
// A malformed acl.yaml returns a non-nil error: silently degrading to
// NopACL on parse failure would invert the operator's intent and boot
// the server allow-all on a typo. Per AGENTS.md "Constructors reject
// nil required fields ... never substitute a no-op silently."
//
// Separated from [buildACL] so the caller can open the store between
// the two phases — v1's [acl.Declarative] needs a [acl.Graph] backed
// by the store.
func loadACLPolicy(cfg Config) (*acl.Policy, error) {
	policy, err := readACLPolicy(cfg)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// File genuinely absent → caller falls back to NopACL by
			// intent. Returning (nil, nil) keeps the call site's
			// "if aclPolicy != nil" check simple; a sentinel error
			// would force every caller to errors.Is unnecessarily.
			return nil, nil //nolint:nilnil // (nil, nil) = no policy intended; caller checks aclPolicy != nil
		}
		return nil, fmt.Errorf("appbuild: load acl.yaml: %w", err)
	}
	// Debug, not Info: this is wiring shared by every CLI command, and an
	// INFO line on each `rela list` trains operators to filter the logger —
	// which would defeat the point. `rela acl audit` is the surface that
	// reports the block at operator-facing volume.
	if types := policy.RelationWriteGrantTypes(); len(types) > 0 {
		slog.Debug("acl: relation_grants active", "relation_types", types)
	}
	return policy, nil
}

// ValidateACLPolicy enforces the schema-dependent invariants of an ACL policy
// ([acl.Policy.ValidateAgainstMetamodel]): identity keys, declared relation
// types, faced write grants, and the identity structure the resolver walks.
//
// It is the one entry point every loader uses — [prepare] for every recipe,
// and the `rela acl` commands and the docs builder — so a policy that fails
// here fails everywhere, and `rela acl audit` cannot report clean on a policy
// the server refuses.
//
// Nil: rejected — a nil policy or metamodel returns an error.
func ValidateACLPolicy(policy *acl.Policy, meta *metamodel.Metamodel) error {
	if policy == nil || meta == nil {
		return errors.New("appbuild: ValidateACLPolicy: policy and metamodel are required")
	}
	if err := policy.ValidateAgainstMetamodel(metamodelView{meta}); err != nil {
		return err
	}
	// Conditional grants (TKT-TKSCSBT, TKT-3X3P163) compile here, with the schema, so
	// every loader that validates gets them, and NewDeclarative refuses a
	// `when:` that skipped this.
	if err := acl.CompileGrantConditions(policy, grantConditionCompiler(meta)); err != nil {
		return err
	}
	return acl.CompileRowConditions(policy, rowConditionCompiler(meta))
}

// metamodelView adapts *metamodel.Metamodel to acl.MetamodelView. The acl
// package deliberately does not depend on internal/metamodel
// (.go-arch-lint.yml), so it declares the narrow view it needs and this
// adapter supplies it. Uniqueness is computed from the already-exported
// EntityDef accessors, keeping it out of Metamodel's public API (plimsoll
// load line).
type metamodelView struct{ m *metamodel.Metamodel }

func (v metamodelView) HasEntityType(entityType string) bool {
	return v.m.HasEntityType(entityType)
}

func (v metamodelView) FaceNames(entityType string) (canonical string, faces []string) {
	return v.m.ResolveAlias(entityType), metamodel.FaceOrderOf(v.m, entityType)
}

func (v metamodelView) DefaultWorld() string {
	return metamodel.EffectiveDefaultWorld(v.m)
}

func (v metamodelView) RelationInfo(relationType string) acl.RelationInfo {
	def, ok := v.m.GetRelationDef(relationType)
	if !ok {
		return acl.RelationInfo{}
	}
	return acl.RelationInfo{
		Exists: true, Content: def.Scope.IsContent(),
		From: def.From, To: def.To,
	}
}

func (v metamodelView) PropertyInfo(entityType, property string) acl.PropertyInfo {
	def, ok := v.m.GetEntityDef(entityType)
	if !ok {
		return acl.PropertyInfo{}
	}
	pd, ok := def.PropertyDefs()[property]
	if !ok {
		return acl.PropertyInfo{}
	}
	return acl.PropertyInfo{Exists: true, Unique: pd.Unique, List: pd.List}
}

// buildACL constructs the production ACL from a policy + a store. The
// store backs the [acl.Graph] adapter the resolver needs for member-of
// walks and ancestor probes. A nil policy yields [acl.NopACL]
// (allow-all) — the absence of acl.yaml is taken as "no access control
// intended," which is different from a malformed acl.yaml (handled in
// [loadACLPolicy]).
//
// Returns both the [acl.ACL] interface (consumed by entitymanager) and
// the concrete *acl.Declarative (consumed by the affordance resolver).
// When the result is a Declarative, both returns reference the same
// value — making the "write authz and affordance verdicts share one
// resolver" invariant textual rather than implicit-via-type-assertion.
// For NopACL the second return is nil.
//
// An error from [acl.NewDeclarative] is propagated, not downgraded:
// the operator wrote a policy and the resolver couldn't accept it; the
// server must fail to boot rather than silently allow-all.
func buildACL(policy *acl.Policy, st store.Store) (acl.ACL, *acl.Declarative, error) {
	if policy == nil {
		return acl.NopACL{}, nil, nil
	}
	// Schema-dependent validation already ran in prepare (validateResolvedPolicy).
	warnUngatedMembership(policy)
	// `st` is passed twice: once via aclstore.NewGraph (the Graph
	// adapter the resolver uses for member-of / ancestor walks), and
	// once as the GraphQueryer (executes MatchingFaces for
	// Request.PermitsRead / ReadableFacesMany). The store.Store
	// interface embeds both — RR-U06D. A future backend or
	// store-wrapping decorator (audit, metrics) MUST forward
	// GraphQueryer or this compiles while the read gate silently uses
	// the wrong store.
	//
	// Both read through store.ReadsView, so a write that marks its ctx is
	// judged on its own open transaction.
	//
	// WithPrincipalLookup supplies the store-backed resolver for the
	// `principal_property` substitution; NewDeclarative requires it iff
	// the policy enables that lookup (else it is an inert dependency).
	// coverage-ignore-start: defensive: the adapters only reject a nil store, and NewDeclarative only errors on nil
	// policy/graph/queryer or a missing principal lookup; policy is non-nil (guarded above), st is the assembled
	// store, and WithPrincipalLookup is always supplied
	reads := store.ReadsView(st)
	graph, err := aclstore.NewGraph(reads)
	if err != nil {
		return nil, nil, fmt.Errorf("appbuild: build acl graph: %w", err)
	}
	lookup, err := aclstore.NewPrincipalLookup(st)
	if err != nil {
		return nil, nil, fmt.Errorf("appbuild: build principal lookup: %w", err)
	}
	d, err := acl.NewDeclarative(policy, graph, reads, acl.WithPrincipalLookup(lookup))
	if err != nil {
		return nil, nil, fmt.Errorf("appbuild: build acl.Declarative: %w", err)
	}
	// coverage-ignore-end
	return d, d, nil
}

// warnUngatedMembership logs a prominent startup warning when the loaded
// policy leaves the membership-relation self-promotion path open: a group
// named in `assignments:` confers a privileged role, but writes to the
// membership relation carry no `requires_permission` gate, so anyone who can
// write that edge can grant themselves the role (RR-7O6Q, TKT-T31NKT).
//
// **Warning, not a refusal.** The hole is pre-existing and the shape is a
// reasonable one inside a trusted team, where the trust boundary is who can
// write to the project at all. Hard-failing the boot would break those
// deployments on upgrade for a risk they have already accepted. The refusal
// is scoped to the case that genuinely changes the stakes — a policy that
// also grants read on a non-default world, where the same hole becomes a
// mechanism for leaking unpublished content — and lands with the world grant
// syntax it needs to be evaluated (TKT-DN37J2).
//
// The condition comes from [acl.Policy.MembershipSelfPromotionOpen], the same
// predicate behind the `rela acl audit` A1-ungated-membership finding, so the
// boot warning and the linter can never disagree.
// warnUndeclaredFaces logs a startup warning when the store holds
// content-state rows that no metamodel declaration can account for: data
// a schema change (or hand edit) stranded. Warning, never a refusal — a
// schema edit must not brick the project; `rela analyze states` lists the
// rows and the data-migration system (FEAT-T3EF5A) is the remedy.
//
// SCOPE (TKT-WAV8XP): the probe only runs for a project where NO entity
// type declares faces. Under TKT-DOFYR1 that was every project, so the
// probe was unconditional; now a project that declares content states has
// legitimate state rows, and counting them would warn about perfectly
// declared drafts on every boot. Warning fatigue on a boot diagnostic is
// how the genuinely stranded case stops being noticed, so the coarse
// probe steps aside for the precise one: `analyze states` subtracts the
// declared set PER TYPE and is authoritative for those projects.
//
// The probe is two COUNTs, not a scan — and therefore NOT a snapshot:
// on a live multi-writer store (the pg listener starts in Open, before
// assemble) a write between the counts can skew the number either way,
// including suppressing the warning on a busy boot. The count is
// ADVISORY; the authoritative report is `rela analyze states`. A store
// error only skips the warning (boot diagnostics must not fail the
// boot) with a Debug trace so the absence is explainable.
func warnUndeclaredFaces(st store.Store, meta *metamodel.Metamodel, projectRoot string) {
	if declaresFaces(meta) {
		return
	}
	ctx := context.Background()
	all, err := st.CountEntities(ctx, store.EntityQuery{Faces: store.AllFaces()})
	if err != nil {
		slog.Debug("appbuild: content-state probe failed; skipping warning", "error", err)
		return
	}
	defaults, err := st.CountEntities(ctx, store.EntityQuery{Faces: store.AtFaces(entity.Face(""))})
	if err != nil {
		slog.Debug("appbuild: content-state probe failed; skipping warning", "error", err)
		return
	}
	if states := all - defaults; states > 0 {
		slog.Warn("appbuild: store holds content-state rows that no metamodel declaration accounts for",
			"project", projectRoot,
			"state_rows", states,
			"detail", "rela analyze states",
			"remedy", "detection only in this version; the data-migration system is the remedy")
	}
}

// declaresFaces reports whether any entity type declares content
// states, i.e. whether the coarse two-COUNT probe above would produce
// false positives for this project.
func declaresFaces(meta *metamodel.Metamodel) bool {
	if meta == nil {
		return false
	}
	for _, def := range meta.Entities {
		if len(def.Faces) > 0 {
			return true
		}
	}
	return false
}

func warnUngatedMembership(policy *acl.Policy) {
	if !policy.MembershipSelfPromotionOpen() {
		return
	}
	rel := policy.EffectiveMembershipRelation()
	slog.Warn("appbuild: ACL membership relation is NOT gated — self-promotion is possible; "+
		"any principal who can write this relation can grant themselves an assigned privileged role",
		"relation", rel,
		"fix", fmt.Sprintf("set role_relations.%s.requires_permission and grant that permission only to admins", rel),
		"docs", "docs/acl-security.md",
		"audit", "rela acl audit")
}

// Config carries the inputs every build of [New] needs, plus
// backend-specific configuration that only some builds consume.
//
// The build-agnostic fields (FS, Paths, ScriptEngine, Audit) are
// required by every scenario — even the postgres build still reads the
// metamodel and templates from the filesystem (see Paths). DatabaseURL
// is consumed only by the postgres build and ignored by the FS and
// memory builds; this is the seam where backend-specific configuration
// enters the composition root without forcing other builds to
// acknowledge it through shared parameters.
type Config struct {
	FS           storage.FS
	Paths        *project.Context
	ScriptEngine *script.Engine
	Audit        audit.Audit

	// DatabaseURL is the PostgreSQL connection string. The caller decides
	// where it comes from: [Discover] takes it from [WithDatabaseURL] or, as a
	// fallback, $RELA_DATABASE_URL; a caller building a Config directly (e.g.
	// rela-desktop, or a per-tenant lookup) simply sets it.
	//
	// The invariant is that a DSN must **never reach a command line** — it
	// carries a password, and a flag would put it in `ps` output and shell
	// history. That is why no binary exposes a --database-url flag. It is NOT
	// an invariant that the value come from the environment; passing it in Go
	// code is fine and is what makes two differently-backed Services
	// constructible in one process.
	//
	// Consumed only by the postgres build; empty (and ignored) in the
	// FS/memory builds.
	DatabaseURL string

	// ObjectStorage, when set, sends new attachment bytes to an S3-compatible
	// bucket instead of the attachments table. [Discover] fills it from
	// $RELA_S3_* (see s3cfg.FromEnv); it carries credentials, so the same
	// never-on-a-command-line rule as DatabaseURL applies. Consumed only by
	// the postgres build; nil keeps bytes in the database.
	ObjectStorage *s3cfg.Config

	// projectConfig is the source operator-authored config is read from:
	// schema.yaml and its includes, acl.yaml, and every file [Services.Config]
	// serves. nil means the files under Paths.Root.
	//
	// Unexported because only a recipe sets it, from a handle it opened: the
	// sqlite recipe layers the project's files in front of the config its
	// database carries (FEAT-UP14BT). It lives on Config rather than on
	// [SharedBase] so a successor base built from [SharedBase.Config] — the
	// schema hot-reload path — reads through the same source.
	projectConfig config.Loader

	// configTable is the database table the project's config may live in,
	// set by the sqlite recipe beside projectConfig. Nil on every other
	// build. [ConfigFilesFor] writes through it.
	configTable configTable
}

// configLoader returns the loader project config is read through.
func (c Config) configLoader() config.Loader {
	if c.projectConfig != nil {
		return c.projectConfig
	}
	return config.NewFSLoader(c.FS, c.Paths.Root)
}

// projectFiles returns the loader for operator-authored project files read
// with containment: scripts, actions, validations, custom/ and apps/. It
// differs from configLoader only without projectConfig, where it
// reads the disk through os.Root rather than through c.FS.
func (c Config) projectFiles() config.Loader {
	if c.projectConfig != nil {
		return c.projectConfig
	}
	return rootfs.New(c.Paths.Root)
}

// validate nil-checks the four build-agnostic collaborators. Each build's
// New calls it first; backend-specific validation (e.g. a required DSN)
// lives in that build's recipe.
func (c Config) validate() error {
	if c.FS == nil {
		return errors.New("appbuild.New: Config.FS is required")
	}
	if c.Paths == nil {
		return errors.New("appbuild.New: Config.Paths is required")
	}
	if c.ScriptEngine == nil {
		return errors.New("appbuild.New: Config.ScriptEngine is required")
	}
	if c.Audit == nil {
		return errors.New("appbuild.New: Config.Audit is required (use audit.Nop{} to opt out)")
	}
	return nil
}

// Discover resolves the project at startDir and constructs every
// service the entry points need. scriptEngine is the long-lived Lua
// engine; production callers pass [script.NewEngine].
//
// Discover constructs a production [audit.Filesystem] under
// .rela/audit/ and resolves the database URL (postgres build) from
// [WithDatabaseURL] when supplied, falling back to the RELA_DATABASE_URL
// environment variable. Neither source is a command-line flag, which is the
// property that matters: a DSN carries a password and must not land in `ps`
// output or shell history. The entry point caller is responsible for stamping
// [principal.Principal] onto the request context (this varies per binary — cli,
// mcp, scheduler, data-entry server).
func Discover(startDir string, scriptEngine *script.Engine, opts ...Option) (*Services, error) {
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover(startDir, fs)
	if err != nil {
		return nil, fmt.Errorf("discover project: %w", err)
	}
	return buildAt(fs, paths, scriptEngine, opts...)
}

// At is [Discover] for a caller that already knows the project root: it
// resolves dir AS the root instead of walking up from it (TKT-SK2QQW).
//
// The distinction matters for anything that BUILT the directory it is about to
// open — the docs capture server standing up a throwaway fixture project being
// the case this exists for. Discovery would walk out of that temp directory and,
// if the temp path happened to sit under a real project, open THAT one: seeding
// fixture entities into a live database and taking its single-writer lock. The
// failure is silent and depends on where TMPDIR points.
//
// Everything downstream is identical to Discover — same audit sink, same DSN
// resolution, same caller responsibility for stamping the principal.
func At(dir string, scriptEngine *script.Engine, opts ...Option) (*Services, error) {
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.At(dir, fs)
	if err != nil {
		return nil, fmt.Errorf("open project at %s: %w", dir, err)
	}
	return buildAt(fs, paths, scriptEngine, opts...)
}

// DiscoverSharedBase is [Discover] for a multi-tenant host: it finds the
// project from startDir and builds the tenant-independent [SharedBase] over
// it, opening no store. Each tenant is then opened with
// [SharedBase.OpenAndAssemble], which takes the tenant's DSN.
//
// The base itself has no DSN and a [audit.Nop] sink. Neither is ever used to
// serve data: OpenAndAssemble replaces both on its copy of the base, so a
// tenant cannot fall back to a shared database or a shared audit file.
func DiscoverSharedBase(startDir string, scriptEngine *script.Engine, opts ...Option) (*SharedBase, error) {
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover(startDir, fs)
	if err != nil {
		return nil, fmt.Errorf("discover project: %w", err)
	}
	project.WarnIfLegacySchema(paths)
	objects, err := resolveObjectStorage(os.Getenv)
	if err != nil {
		return nil, err
	}
	return NewSharedBase(Config{
		FS:            fs,
		Paths:         paths,
		ScriptEngine:  scriptEngine,
		Audit:         audit.Nop{},
		ObjectStorage: objects,
	}, opts...)
}

// DiscoverCacheDir finds the project from startDir, as [Discover] does, and
// returns its cache directory (.rela). It opens no store and builds no
// services. `rela-server tenant erase` uses it to find the per-tenant audit
// directories under the cache directory.
func DiscoverCacheDir(startDir string) (string, error) {
	paths, err := project.Discover(startDir, storage.NewSafeFS(storage.NewOsFS()))
	if err != nil {
		return "", fmt.Errorf("discover project: %w", err)
	}
	return paths.CacheDir, nil
}

// DiscoverRoot finds the project from startDir and returns its root, as
// [project.FindRoot] does: "" when startDir is in no project. It opens no
// store and builds no services. Entry points use it to judge tenant mode
// before they open anything.
func DiscoverRoot(startDir string) (string, error) {
	root, err := project.FindRoot(startDir, storage.NewSafeFS(storage.NewOsFS()))
	if err != nil {
		return "", fmt.Errorf("discover project: %w", err)
	}
	return root, nil
}

// buildAt is the shared tail of [Discover] and [At]: everything after the
// project root is resolved. Split so the two entry points cannot drift in what
// they wire — only in HOW they answer "which directory is the root".
func buildAt(
	fs storage.FS, paths *project.Context, scriptEngine *script.Engine, opts ...Option,
) (*Services, error) {
	// Shared startup path for cli, mcp, scheduler and the data-entry server —
	// warns at most once per process.
	project.WarnIfLegacySchema(paths)
	auditSink, auditErr := audit.NewFilesystem(filepath.Join(paths.CacheDir, "audit"))
	// coverage-ignore-start: defensive: audit.NewFilesystem only errors on an empty dir; filepath.Join(paths.CacheDir,
	// "audit") is never empty
	// because project.Discover always sets a non-empty CacheDir
	if auditErr != nil {
		return nil, fmt.Errorf("build audit sink: %w", auditErr)
	}

	// coverage-ignore-end
	objects, err := resolveObjectStorage(os.Getenv)
	if err != nil {
		return nil, err
	}
	return New(Config{
		FS:            fs,
		Paths:         paths,
		ScriptEngine:  scriptEngine,
		Audit:         auditSink,
		DatabaseURL:   resolveDatabaseURL(opts, os.Getenv),
		ObjectStorage: objects,
	}, opts...)
}

// readACLPolicy reads acl.yaml from the project's config source: straight
// from disk when the project has no other source, so the fs, memory and
// postgres builds keep their exact behavior, and through the config loader
// when a recipe supplied one.
func readACLPolicy(cfg Config) (*acl.Policy, error) {
	const name = "acl.yaml"
	if cfg.projectConfig == nil {
		return acl.LoadPolicy(filepath.Join(cfg.Paths.Root, name))
	}
	data, err := cfg.projectConfig.Load(context.Background(), name)
	if err != nil {
		return nil, err // preserves os.ErrNotExist for errors.Is
	}
	return acl.ParsePolicy(data, name)
}

// loadMetamodel loads schema.yaml, its includes and the migration check
// from the project's config source. With a recipe-supplied loader the
// metamodel is read through a read-only view of it, so a schema carried
// only in the database loads like one on disk.
func loadMetamodel(ctx context.Context, cfg Config) (*metamodel.Metamodel, error) {
	fsys := cfg.FS
	if cfg.projectConfig != nil {
		view, err := config.NewStorageFS(ctx, cfg.projectConfig, cfg.Paths.Root)
		if err != nil {
			return nil, err
		}
		fsys = view
	}
	meta, _, err := metamodel.NewFSLoader(fsys, cfg.Paths.SchemaPath).Load(ctx)
	return meta, err
}

// SharedBase holds the build-agnostic inputs resolved by [prepare] and
// consumed by [assemble]: the validated config, applied options, the
// resolved ACL (+ parsed policy), and the loaded metamodel. The
// per-scenario New recipes thread this between prepare → openBackend →
// assemble so the shared steps are written exactly once.
// SharedBase is the tenant-independent half of construction: the validated
// config, the applied options, the parsed `acl.yaml` policy, and the loaded
// metamodel. Nothing in it is derived from a store, so ONE base can be built
// per process and assembled against several stores.
//
// Build it with [NewSharedBase]; turn it into a [Services] with
// [SharedBase.Assemble] (which the per-backend New recipes call for you).
//
// # What is shared and what is not
//
// The split is NOT along the [Services] field list, which is the intuitive but
// wrong reading. `acl.Declarative` is constructed from the STORE — it needs a
// store-backed `acl.Graph` for group expansion and containment inheritance —
// so the ACL *policy* is shared while the ACL *evaluator* is per-store. Same
// for `lua.ReadDeps`, which closes over the store. That is precisely why ACL
// construction is deferred out of this type and into [SharedBase.Assemble].
//
// # Shared values must not be mutated during assembly
//
// `meta` and `aclPolicy` are POINTERS handed to every assembled Services. A
// mutation through either during assembly would be visible to every other
// consumer of the same base — a cross-tenant defect in a multi-tenant host, and
// a cross-project one on the desktop. Assembly only reads them (the metamodel
// consumers derive new values: `transitions.CompileTransitions`, `NewEngineFromMetamodel`),
// and TestSharedBase_AssemblyDoesNotMutateSharedValues pins it.
type SharedBase struct {
	// channelFiles holds the runner of channel file scans; the data-entry
	// host installs it ([SetChannelFileRunner]), and a reassembly keeps it.
	channelFiles *channelFileRunners
	cfg          Config
	opts         options
	acl          acl.ACL
	aclPolicy    *acl.Policy
	meta         *metamodel.Metamodel
	worlds       worlds.Compiled
	// conns is the parsed connections.yaml (TKT-01KZSO), empty when the
	// file is absent. Parsed here so an invalid file fails the boot.
	conns tokenstore.Connections
	// realtime is the compiled realtime.yaml holder, loaded here so an
	// invalid file fails the boot. It is shared by every Services assembled
	// from this base, like meta: it derives from config files only.
	realtime *RealtimeConfig
	// flows is the compiled flows.yaml, nil when it declares no flows.
	// Compiled here so an invalid file fails the boot, like realtime.yaml.
	flows *flowcfg.Compiled
	// triggers are the flows.yaml `triggers:` rules, nil when it declares none.
	// Decoded here so an invalid rule fails the boot.
	triggers []triggers.Rule
	// hooks are the flows.yaml `hooks:`, nil when it declares none.
	hooks *savehook.Set
	// flowsPolicy is the acl.yaml policy flows compiled against (see
	// [flowConfigPolicy]). The engine compiles older run versions against
	// it too. Nil when the project has no acl.yaml.
	flowsPolicy *acl.Policy
	reassemblyState
	// validationMode is the deployment's validation policy, resolved once
	// per base by [validationModeFor] so a bad value fails the boot.
	validationMode entitymanager.ValidationMode
}

// reassemblyState groups the resources carried across a configuration reload.
type reassemblyState struct {
	// reassembly marks a base built to re-assemble against an ALREADY-OPEN
	// store, so [assemble] skips the store-open-only steps. Set by
	// [SharedBase.ForReassembly]; false for a base that will open its own store.
	reassembly bool
	// reassemblyOverrides are the predecessor's backend handles (migration
	// record, state, comments, channels, flow runs, records, the store
	// schema refresher), reused by a re-assembly so it reads the same
	// backend. The file record backend serializes writers with an
	// in-process mutex, so it must be shared too. Empty for a first assembly.
	reassemblyOverrides backendOverrides
	// attachLocker is the predecessor's attachment lock, reused by a
	// re-assembly. Nil for a first assembly, which takes lock.For(store).
	attachLocker lock.Locker
	// pileStore is the predecessor's piles backend, reused by a re-assembly
	// for the same reason as attachLocker. Nil for a first assembly.
	pileStore piles.Store
	// proposals is the predecessor's proposal store and rate limit, reused
	// for the same reason. Empty for a first assembly.
	proposals proposalsShared
	// leaseShared is the predecessor's lease backend and hub, reused for the
	// same reason. Empty for a first assembly.
	leaseShared leaseShared
	// idpRoles is the predecessor's IdP role store, reused so the in-memory
	// fallback survives a schema reload. Nil for a first assembly.
	idpRoles *idproles.Store
	// realtimeLocal is the predecessor's process-local channel state (rate
	// buckets, ephemeral signals, live subscribers), reused so a schema
	// reload resets none of them. Nil for a first assembly.
	realtimeLocal *realtime.Local
	// channelHints is the predecessor's hint relay, reused with
	// realtimeLocal. Nil for a first assembly or a backend without hints.
	channelHints *hintRelay
	// dueWake is the predecessor's session due-time wake, reused with
	// realtimeLocal. Nil for a first assembly.
	dueWake *realtime.DueWake
	// sqlAudit is the database audit sink: the predecessor's on a
	// re-assembly, so one sink serves the whole reassembly chain. Nil
	// otherwise; [withSQLAudit] then builds one on a database tier.
	sqlAudit *sqlaudit.Sink
}

// attachmentLocker is the predecessor's attachment lock on a re-assembly,
// and a fresh lock for st otherwise.
func (b *SharedBase) attachmentLocker(st store.Store) lock.Locker {
	if b.attachLocker != nil {
		return b.attachLocker
	}
	return lock.For(st)
}

// IsReassembly reports whether this base is marked to re-assemble against an
// already-open store (see [SharedBase.ForReassembly]).
func (b *SharedBase) IsReassembly() bool { return b.reassembly }

// ForReassembly returns a copy of this base marked as re-assembling against a
// store that is already open — the schema hot-reload case (TKT-NU247U).
//
// It skips the store-open-only work in [SharedBase.Assemble]: today that is
// the postgres derived-schema reconciliation, which issues DDL and is
// documented boot-only on `pgstore.Store.Reconcile`. Everything metamodel-
// derived is still rebuilt, which is the point of reloading.
//
// Use it for EVERY assembly after the first against a given store. A base
// used to open a store must not be marked.
//
// prev is the assembly being succeeded. The successor's entity manager reuses
// its attachment lock: an in-memory lock only excludes holders of the same
// instance, so a fresh one would let an upload under the old schema race a
// face delete under the new one.
// It reuses the piles and lease backends for the same reason: the KV
// backends serialize writers with an in-process mutex. The piles and lease
// SERVICES are rebuilt, so their access checks follow the reloaded ACL.
// It carries prev's store schema refresher too: the caller applies the new
// schema to the store with [RefreshStoreSchema] once the successor is in
// force.
// It keeps prev's [WithWithheldHostConfig] and [WithServerAIConfig] too. A reload builds its base
// from the config alone, and withholding must not end with it: stdio MCP
// in tenant mode reloads on every schema edit.
// It keeps prev's proposal store and rate limit, for the same reason as the
// piles backend.
//
// Nil: rejected by use — prev is dereferenced.
func (b *SharedBase) ForReassembly(prev *Services) *SharedBase {
	next := *b
	next.reassembly = true
	next.attachLocker = prev.attachLocker
	next.pileStore = prev.pileStore
	next.proposals = prev.proposals
	next.leaseShared = prev.leaseShared
	next.idpRoles = prev.idpRoles
	next.realtimeLocal = prev.realtimeLocal
	next.channelHints = prev.channelHints
	next.dueWake = prev.dueWake
	if prev.base != nil {
		next.channelFiles = prev.base.channelFiles
		if next.opts.withheld == "" {
			next.opts.withheld = prev.base.opts.withheld
		}
		if next.opts.serverAI.data == nil {
			next.opts.serverAI = prev.base.opts.serverAI
		}
	}
	next.sqlAudit = prev.sqlAudit
	next.reassemblyOverrides = prev.overrides
	next.reassemblyOverrides.recordStore = prev.recordStore
	return &next
}

// Worlds returns the compiled world scopes this base was built from.
//
// Compiled once here because compilation is metamodel-derived and therefore
// tenant-independent — the same reason `meta` lives on the base. It is
// compiled at boot so an invalid face name fails startup rather than the
// first request that needs a world.
//
// Consumed through [CompiledWorlds], which the data-entry app's `NewApp`
// uses to resolve a `?world=` name to its scope (TKT-WAV8XP PR-D).
func (b *SharedBase) Worlds() worlds.Compiled { return b.worlds }

// Meta returns the loaded metamodel this base was built from. Exposed so a host
// holding one base can answer "what schema am I serving?" without assembling a
// Services first.
func (b *SharedBase) Meta() *metamodel.Metamodel { return b.meta }

// Config returns the validated [Config] this base was built from.
//
// Exposed so a host can build a SUCCESSOR base from the same inputs — which is
// how a schema hot-reload re-reads `schema.yaml` without re-discovering the
// project (TKT-NU247U). The returned value is a copy of a struct of handles;
// mutating it does not affect this base, but the FS, ScriptEngine and Audit it
// names are shared, which is exactly what makes the successor equivalent.
func (b *SharedBase) Config() Config { return b.cfg }

// Paths returns the project context this base was built from.
func (b *SharedBase) Paths() *project.Context { return b.cfg.Paths }

// ProjectConfig returns the loader this base reads project config files
// through, the same one every Services assembled from it uses.
func (b *SharedBase) ProjectConfig() config.Loader { return b.cfg.configLoader() }

// CacheDir returns the cache directory of the project this base was built
// from, where a tenant host keeps each tenant's audit log.
func (b *SharedBase) CacheDir() string { return b.cfg.Paths.CacheDir }

// UserEntityType returns the entity type acl.yaml names for the people who
// use the project, which a tenant host counts for usage. It is empty when
// the project has no policy or the policy names none.
func (b *SharedBase) UserEntityType() string { return PersonType(b.aclPolicy) }

// PersonType returns the user_entity_type of policy, or "" for a nil
// policy or one that names none.
func PersonType(policy *acl.Policy) string {
	if policy == nil {
		return ""
	}
	return strings.TrimSpace(policy.UserEntityType)
}

// NewSharedBase builds the tenant-independent half of construction once:
// validate config, apply options, parse `acl.yaml`, load and validate the
// metamodel. It opens no store and touches no database.
//
// Use it when one process serves several stores from one project
// configuration — a multi-tenant host (RES-D54281), or any caller that would
// otherwise re-read and re-validate the same metamodel per store. The
// single-store path is [New] / [Discover], which call this internally.
func NewSharedBase(cfg Config, opts ...Option) (*SharedBase, error) {
	return prepare(cfg, opts)
}

// prepare runs the build-agnostic front half of construction: validate
// config, apply options (so a caller-supplied [WithACL] wins over the
// auto-loaded policy), resolve the ACL, and load the metamodel from
// disk. Every build's New calls this before opening its backend.
//
// Resolving the ACL here (rather than in each recipe) lets us tell
// "operator chose NopACL explicitly" from "operator passed nothing and
// the project has no acl.yaml" — both end up NopACL, but only the
// latter triggers the "consider adding an acl.yaml" warning an entry
// point may render.
// hostConfigFor returns the host config for one assembled store: the
// [WithHostConfig] source, else the project's .rela directory.
//
// Under [WithWithheldHostConfig] the source is wrapped in a [withheldHost].
func (b *SharedBase) hostConfigFor(stateKV state.KV) (lua.HostConfig, error) {
	var host lua.HostConfig = hostconfig.Dir(b.cfg.Paths.CacheDir)
	if b.opts.hostConfig != nil {
		h, err := b.opts.hostConfig(stateKV)
		if err != nil {
			return nil, fmt.Errorf("host config: %w", err)
		}
		host = h
	}
	if b.opts.serverAI.data != nil {
		host = serverAIHost{inner: host, data: b.opts.serverAI.data}
	}
	if b.opts.withheld != "" {
		host = withheldHost{inner: host, err: fmt.Errorf("%s: %w", b.opts.withheld, lua.ErrHostConfigWithheld)}
	}
	return host, nil
}

func prepare(cfg Config, opts []Option) (*SharedBase, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}

	var o options
	for _, opt := range opts {
		opt(&o)
	}
	if err := o.serverAI.load(); err != nil {
		return nil, err
	}
	resolvedACL := o.acl
	var aclPolicy *acl.Policy
	if resolvedACL == nil {
		// Load the policy YAML up front; ACL construction is deferred
		// to [assemble] because the v1 [acl.Declarative] needs a
		// store-backed [acl.Graph] adapter and the store isn't open
		// yet at this point in the build.
		var err error
		aclPolicy, err = loadACLPolicy(cfg)
		if err != nil {
			return nil, err
		}
		if err := amendPolicy(aclPolicy, o.policyAmendment); err != nil {
			return nil, err
		}
	}

	meta, err := loadMetamodel(context.Background(), cfg)
	if err != nil {
		return nil, fmt.Errorf("load metamodel: %w", err)
	}

	// A flows.yaml that declares flows adds the `_flow-run` type before the
	// policy is validated, so the ACL injects the engine role (TKT-9IT3LN8).
	flowsData, err := readFlowsFile(context.Background(), cfg.configLoader())
	if err != nil {
		return nil, err
	}
	if meta, err = withFlowRuns(flowsData, meta); err != nil {
		return nil, err
	}

	// The policy is checked against the schema once per base, before any
	// store opens, so every recipe fails the boot the same way.
	if vErr := validateResolvedPolicy(resolvedACL, aclPolicy, meta); vErr != nil {
		return nil, vErr
	}
	flowsPolicy, err := flowConfigPolicy(cfg, resolvedACL, aclPolicy, meta, flowsData)
	if err != nil {
		return nil, err
	}
	flows, err := compileFlows(flowsData, meta, flowsPolicy)
	if err != nil {
		return nil, err
	}
	triggerRules, hooks, err := loadTriggersAndHooks(flowsData, meta, aclPolicy, cfg.projectFiles())
	if err != nil {
		return nil, err
	}

	// Compile the declared worlds here, at assembly, so a bad face name is
	// a startup failure rather than a lurking runtime one. The loader checks
	// world STRUCTURE; the face GRAMMAR is checked here because metamodel
	// may not import entity under arch-lint (TKT-WAV8XP, internal/worlds).
	compiledWorlds, err := worlds.Compile(meta)
	if err != nil {
		return nil, fmt.Errorf("compile worlds: %w", err)
	}

	// Compile the declared query scopes for the same reason, and at the same
	// point: a scope that does not compile must fail the BOOT, not the first
	// page that happens to use it. Compiling here rather than only in the
	// data-entry wiring means every entry point pays the check, so `rela
	// validate` cannot report clean on a schema rela-server would refuse.
	//
	// The result is discarded — httpapi compiles its own, from a metamodel
	// that reloads at runtime (see appbuild.QueryScopes). This call is the
	// gate, not the supply.
	compiledScopes, err := scopes.Compile(meta)
	if err != nil {
		return nil, fmt.Errorf("compile query scopes: %w", err)
	}
	warnQueryScopes(&compiledScopes, meta, aclPolicy)
	warnWriteRules(meta, aclPolicy)
	warnEveryoneOpensFieldBlocks(meta, aclPolicy)
	if problems := QueryScopeTraversalFieldErrors(&compiledScopes, meta, aclPolicy); len(problems) > 0 {
		return nil, fmt.Errorf("compile query scopes: %s", strings.Join(problems, "; "))
	}
	if problems := validator.CheckRules(meta); len(problems) > 0 {
		return nil, fmt.Errorf("compile validation rules: %s", strings.Join(problems, "; "))
	}

	// An invalid connections.yaml fails the boot rather than leaving every
	// connector without tokens behind a log line.
	conns, err := loadConnections(context.Background(), cfg.configLoader())
	if err != nil {
		return nil, err
	}

	// An invalid realtime.yaml fails the boot too, as app.yaml does.
	rt, err := newRealtimeConfig(cfg, &o, aclPolicy, meta)
	if err != nil {
		return nil, err
	}

	mode, err := validationModeFor(cfg)
	if err != nil {
		return nil, fmt.Errorf("validation mode: %w", err)
	}
	// Advisory is the default, so it is logged at debug: every CLI command
	// prints info-level logs.
	if mode == entitymanager.ValidationStrict {
		slog.Info("validation mode is strict: required, type and value errors refuse a write")
	} else {
		slog.Debug("validation mode is advisory", "mode", mode.String())
	}

	return &SharedBase{
		cfg: cfg, opts: o, acl: resolvedACL, aclPolicy: aclPolicy,
		meta: meta, worlds: compiledWorlds, conns: conns, realtime: rt, flows: flows, flowsPolicy: flowsPolicy,
		triggers: triggerRules, hooks: hooks, validationMode: mode, channelFiles: &channelFileRunners{},
	}, nil
}

// validateResolvedPolicy runs [ValidateACLPolicy] on whichever policy prepare
// settled on: the loaded acl.yaml, or the policy of an injected
// *acl.Declarative ([WithACL]). Running it here, once per [SharedBase], is
// what makes a policy the metamodel rejects a boot failure on every recipe.
//
// An injected ACL that is not a *acl.Declarative (NopACL, ReadOnlyACL, a test
// double) carries no policy and is exempt.
func validateResolvedPolicy(injected acl.ACL, loaded *acl.Policy, meta *metamodel.Metamodel) error {
	policy := resolvedPolicy(injected, loaded)
	if policy == nil {
		return nil
	}
	if err := ValidateACLPolicy(policy, meta); err != nil {
		return fmt.Errorf("appbuild: acl.yaml does not match the schema: %w", err)
	}
	for _, rel := range acl.RoleRelationsNoMemberHolds(policy, metamodelView{meta}) {
		slog.Warn("appbuild: ACL role relation can never confer its role: no principal or group "+
			"can be its source, so it never matches (is it declared against the relation's direction?)",
			"relation", rel,
			"fix", fmt.Sprintf("remove role_relations.%s, or point it at a relation whose source is a user or group", rel),
			"docs", "docs/acl-security.md")
	}
	return nil
}

// resolvedPolicy is the policy prepare settled on: the injected
// *acl.Declarative's, else the loaded acl.yaml. Nil: no policy.
func resolvedPolicy(injected acl.ACL, loaded *acl.Policy) *acl.Policy {
	if d, ok := injected.(*acl.Declarative); ok {
		return d.Policy()
	}
	return loaded
}

// assemble runs the build-agnostic back half: it takes the opened store
// + searcher (built by the per-scenario openBackend) and wires every
// remaining collaborator — automation, tracer, templater, config loader,
// lua read deps, entitymanager, validator, state KV — into a [Services].
//
// Keeping this shared is the invariant that prevents the three New
// recipes from drifting: a recipe may CHOOSE and ORDER backend steps,
// but build-agnostic wiring lives here and nowhere else.
//
// visible may be nil: assemble then derives the generic
// search.NewVisible(searcher, st) wrapper, the correct ACL-scoped
// search implementation for every in-process store. The postgres
// recipe passes its native implementation instead.

// resolveACL settles which ACL the services use, now that the store is open.
//
// Deferred out of prepare because acl.Declarative needs a store-backed Graph.
// A missing policy yields NopACL, but an error from the Declarative
// constructor is propagated — booting allow-all on a policy that failed to
// parse would silently disable authorization.
func resolveACL(base *SharedBase, st store.Store) (acl.ACL, *acl.Declarative, error) {
	if base.acl == nil {
		return buildACL(base.aclPolicy, st)
	}
	// RR-36UL: when WithACL was passed a *acl.Declarative, surface it as the
	// declarative value too so the affordance resolver path picks it up.
	// Without this, a caller wiring WithACL(declarative) silently gets
	// NopFieldVerdictResolver because Services.ACLDeclarative() returns nil.
	d, _ := base.acl.(*acl.Declarative)
	return base.acl, d, nil
}

// Assemble wires this base against one opened store into a [Services].
//
// Call it once per store. The base is reusable: every value it holds is
// tenant-independent, and assembly only reads them (see the type doc). The
// per-backend New recipes call this for you after opening their store; a
// multi-store host calls it directly, once per store.
//
// The caller owns closing the returned [Services] — and only that Services.
// [Services.Close] tears down the store and search closer it was assembled
// with, never anything belonging to the base, so evicting one assembled
// Services leaves the base and every sibling usable.
//
// visible may be nil: Assemble then derives the generic
// search.NewVisible(searcher, st) wrapper, which is correct for every
// in-process store. The postgres recipe passes its native implementation.
func (b *SharedBase) Assemble(
	st store.Store, searcher search.Searcher,
	visible search.VisibleSearcher, searchCloser io.Closer,
) (*Services, error) {
	return assemble(b, st, searcher, visible, searchCloser, b.reassemblyOverrides)
}

// OpenAndAssemble opens this build's backend for dsn and assembles the base
// over it. A multi-tenant host calls it once per tenant, so the config this
// base parsed is parsed once for all of them.
//
// The tenant's DSN replaces the base's own on a copy of the base. Every
// per-store reader of the DSN (the store's pool and the job queue) sees the
// tenant's, and the shared base keeps its own.
//
// Two more inputs are replaced on that copy, because they hold data rather
// than config:
//
//   - the audit sink. Assembly writes the tenant's audit records to the
//     database log in the tenant's own schema (TKT-USQBMG6), so no tenant
//     shares the base's Config.Audit (TKT-SNVR8UV) and erasing the schema
//     erases them. A build that assembles no database log is refused, so a
//     tenant never runs without an audit trail.
//   - the script engine is a new one, because an engine owns the process-wide
//     Lua cache behind `rela.cache`, keyed by script path. A shared engine
//     would hand a value one tenant's script stored to the same script
//     running for another tenant.
//
// Only the postgres build supports it, because only its store and runtime
// state are addressed by the DSN. The other builds keep data or runtime state
// (piles, comments, settings) in the project directory, so they return an
// error rather than hand every tenant the same data.
//
// A base marked by [SharedBase.ForReassembly] is refused: it assembles over a
// store that is already open, and this opens a new one.
func (b *SharedBase) OpenAndAssemble(ctx context.Context, dsn string) (*Services, error) {
	if b.reassembly {
		return nil, errors.New("appbuild: OpenAndAssemble needs a base that opens its own store, not a reassembly base")
	}
	if dsn == "" {
		return nil, errors.New("appbuild: OpenAndAssemble needs the tenant's DSN; it was empty")
	}
	tenantBase := *b
	tenantBase.cfg.DatabaseURL = dsn
	// The database log replaces this during assembly; the check below
	// refuses a tenant whose build assembled none.
	tenantBase.cfg.Audit = audit.Nop{}
	tenantBase.cfg.ScriptEngine = script.NewEngine()
	svc, err := openAndAssemble(ctx, &tenantBase)
	if err != nil {
		return nil, err
	}
	if svc.sqlAudit == nil {
		_ = svc.Close()
		return nil, errors.New("appbuild: OpenAndAssemble assembled no database audit log for the tenant")
	}
	return svc, nil
}

// buildEntityManager assembles the write-path manager from the collaborators
// assemble has already derived. Extracted purely to keep assemble within the
// funlen budget; it makes no decisions of its own.
func buildEntityManager(
	base *SharedBase, st store.Store, aliases entitymanager.AliasRewriter,
	templater entitymanager.TemplateLoader, resolvedACL acl.ACL,
	autoEngine *triggers.Engine, cascadeRunner *autocascade.Runner,
	readDeps lua.ReadDeps, pileWriter lua.PileWriter, versions store.VersionService, tw TransitionWiring,
	computedSet *computed.Set, attachLocker lock.Locker, fieldGate entitymanager.FieldWriteGate,
	guard guardInputs, reserved entitymanager.ReservedIDs,
) (*entitymanager.Manager, error) {
	// Boot refuses a realtime.yaml that would strand stored channels.
	anchorGuard, err := channelGuardFor(base, guard)
	if err != nil {
		return nil, err
	}
	mgr, err := entitymanager.New(entitymanager.Deps{
		AliasRewriter: aliases,
		Store:         st,
		Meta:          base.meta,
		Templater:     templater,
		Audit:         base.cfg.Audit,
		ACL:           resolvedACL,
		Automations:   autoEngine,
		Cascade:       cascadeRunner,
		ScriptRunner: cascadeScriptRunner(base.cfg.ScriptEngine, readDeps, st, base.cfg.Audit,
			base.worlds, pileWriter),
		VersionRecorder:         versionRecorderFor(versions),
		RelationVersionRecorder: relationVersionRecorderFor(versions),
		Computed:                computedSet,
		Transitions:             tw.Enforcer,
		FieldGate:               fieldGate,
		TransitionGuard:         tw.Guard,
		TransitionGraph:         tw.Graph,
		// The copy deps (TKT-WRLDAPI item 5). Before this, NONE of the three
		// was wired in any deployment — so every guarded copy 403'd
		// ("no guard is wired") and every copy's source read took the
		// no-policy branch, which CopyReadGate's own godoc says must never
		// happen on a deployment that has a policy.
		//
		// CopyGuard reuses tw.Guard: entitymanager.CopyGuard and
		// transitions.PermissionGuard are the same shape ON PURPOSE, so a copy's
		// `guard:` and a transition's ask the identical question of the
		// identical implementation and cannot drift into asking different
		// ones.
		CopyGuard:      tw.Guard,
		CopyReadGate:   tw.ReadGate,
		CopyVisibility: tw.Visibility,
		// One lock instance shared with every attachment service built
		// from this manager (entitymanager.AttachmentsOf), so the copy
		// engine, face deletes and uploads exclude each other.
		AttachmentLocker: attachLocker,
		AnchorGuard:      anchorGuard,
		TxHooks: entitymanager.TxHooks{
			RenameGuard: flowRenameGuardFor(st, guard.flowRuns),
			CreateHook:  guard.flowStarts.hook(),
			UpdateHook:  guard.flowEvents.hook(),
			Save:        saveHooksFor(base.hooks),
		},
		ValidationMode: base.validationMode,
		Clock:          base.clock(),
		ReservedIDs:    reserved,
	})
	if err != nil {
		return nil, fmt.Errorf("build entitymanager: %w", err)
	}
	return mgr, nil
}

// resolveVisibleSearcher derives an ACL-scoped searcher when the caller did not
// supply one. A recipe may pass its own (the postgres build has a DB-backed
// implementation); everything else gets the generic decorator.
func resolveVisibleSearcher(
	visible search.VisibleSearcher, searcher search.Searcher, st store.Store,
) (search.VisibleSearcher, error) {
	if visible != nil {
		return visible, nil
	}
	v, err := search.NewVisible(searcher, st)
	if err != nil {
		return nil, fmt.Errorf("appbuild: derive VisibleSearcher: %w", err)
	}
	return v, nil
}

// backgroundServices holds the optional per-assembled subsystems and the stop
// functions Services.Close tears down. Grouped so assemble stays readable as
// more optional services are added — each is independently nil-able and none
// may fail boot.
type backgroundServices struct {
	gcStop         func()
	reevaluateGate func(context.Context) error
	softDeleteStop func()
	mailStop       func()
	mail           *mailRuntime
	// host is the host config the mail runtime was built from, kept for the
	// writer runtimes Services builds later.
	host lua.HostConfig
}

// startBackgroundServices launches the optional per-store subsystems: the
// data-migration gate and GC sweep, the soft-delete GC, and the mail outbox
// worker.
//
// Neither may fail boot. Each returns a stop function that is always safe to
// call, so Close needs no nil checks beyond the ones it already has.
func startBackgroundServices(
	base *SharedBase, st store.Store, stateKV state.KV, migState datamigration.StateStore,
	cfgLoader config.Loader, versions store.VersionService, refs *refHolders,
	mgr *entitymanager.Manager, q jobs.Client, host lua.HostConfig,
) backgroundServices {
	cfg := base.cfg

	softDeleteStop := startSoftDeleteGC(mgr, q, base.clock(),
		envDuration("RELA_SOFT_DELETE_DELAY", defaultSoftDeleteDelay),
		envDuration("RELA_SOFT_DELETE_GC_INTERVAL", defaultSoftDeleteGCInterval))

	gcStop, reevaluateGate := startDataMigration(
		stateKV, migState, base.meta, st, cfg.Audit, versions, refs.comments, refs.proposals,
		migrationLockDir(cfg), hasMigrationsVia(cfgLoader),
	)

	// Mail is optional and never fails boot. The outbox itself is discarded
	// here: nothing can enqueue until the declarative layer (TKT-U2R7GU)
	// lands, and storing a handle no code reads would look wired when it is
	// not. Only the stop function is retained, because Close genuinely uses it.
	mailRuntime, mailStop := startMailRuntime(mailHost(host), base.opts.seams.mail)

	return backgroundServices{
		gcStop:         gcStop,
		reevaluateGate: reevaluateGate,
		softDeleteStop: softDeleteStop,
		mailStop:       mailStop,
		mail:           mailRuntime,
		host:           host,
	}
}

// stop ends the workers [startBackgroundServices] launched. assemble calls it
// when a later step fails, so a failed tenant open leaves no worker running
// against a store and pool its caller is about to close. A successful assembly
// hands these stop functions to [Services] instead.
func (b backgroundServices) stop() {
	b.mailStop()
	b.gcStop()
	b.softDeleteStop()
}

// migrationLockDir is the directory the data-migration lock file goes in, or
// "" for a process-local lock. The lock file is written with os calls, not
// through cfg.FS, so an in-memory FS must not get one: [NewInMemory] promises
// no disk writes, and no other process can open its store anyway.
func migrationLockDir(cfg Config) string {
	if inMemoryFS(cfg.FS) {
		return ""
	}
	return cfg.Paths.CacheDir
}

// resolveACLAndFieldPolicy resolves the ACL and derives the field policy that
// depends on it. They are returned together because the policy is a function
// of the resolved Declarative: splitting them invites a caller that has one
// without the other, which is precisely the state that left three read paths
// ungated (TKT-BUYEW1).
//
// The field policy carries the flow edit ceiling, which reads the run store,
// so this opens the run store first and records it in overrides for
// buildRefHolders.
func resolveACLAndFieldPolicy(
	base *SharedBase, st store.Store, overrides *backendOverrides,
) (acl.ACL, *acl.Declarative, fieldPolicy, error) {
	ceiling, err := openFlowEdits(base, st, overrides)
	if err != nil {
		return nil, nil, fieldPolicy{}, err
	}
	if base.acl == nil {
		c, cerr := compileDeclarative(base.aclPolicy, base.meta, st, ceiling)
		return c.acl, c.declarative, c.fields, cerr
	}
	resolvedACL, aclDeclarative, err := resolveACL(base, st)
	if err != nil {
		return nil, nil, fieldPolicy{}, err
	}
	fp, err := buildFieldPolicy(base.meta, st, aclDeclarative, ceiling)
	if err != nil {
		return nil, nil, fieldPolicy{}, err
	}
	return resolvedACL, aclDeclarative, fp, nil
}

// compiledPolicy is acl.yaml compiled against one store: the write ACL, the
// declarative evaluator behind it, and the field policy.
type compiledPolicy struct {
	acl         acl.ACL
	declarative *acl.Declarative
	fields      fieldPolicy
}

// compileDeclarative checks policy against meta and compiles it over st.
// It is the one compile sequence for acl.yaml: assembly and
// [PolicyChannelService] both use it, so a gate added here holds for both.
// A nil policy compiles to NopACL with permissive field rules. A policy
// that does not validate or compile is an error, never a permissive
// fallback.
//
// ceiling is the flow edit ceiling for the write gate, nil for none.
func compileDeclarative(
	policy *acl.Policy, meta *metamodel.Metamodel, st store.Store, ceiling affordances.FlowEditCeiling,
) (compiledPolicy, error) {
	if err := validateResolvedPolicy(nil, policy, meta); err != nil {
		return compiledPolicy{}, err
	}
	a, d, err := buildACL(policy, st)
	if err != nil {
		return compiledPolicy{}, err
	}
	fp, err := buildFieldPolicy(meta, st, d, ceiling)
	if err != nil {
		return compiledPolicy{}, err
	}
	return compiledPolicy{acl: a, declarative: d, fields: fp}, nil
}

// cascadeReadDeps builds the static lua.ReadDeps backing automation cascades.
//
// Cascade reads are ACL-BOUND to the ACTING USER (DEC-O59WM4, RR-XC0URX): an
// automation fires in response to someone's write and runs on that person's
// ctx, so it reads their view — symmetric with its write path, which already
// gates through entitymanager and needs an explicit allow_acl_bypass to
// elevate. Escalating reads is deliberately NOT a config default; it is
// TKT-ACSBSA (an admin-handle extension), so a cascade that needs more must ask
// for it in the open.
//
// Field-level `visible:` redaction applies here too (TKT-BUYEW1) — a Lua action
// can send what it reads onward exactly as a scheduled job can, so it must not
// see property values the same principal has redacted everywhere else.
func (b *SharedBase) cascadeReadDeps(
	st store.Store, tr tracer.Tracer, searcher search.Searcher, stateKV state.KV,
	d *acl.Declarative, redactor visibility.FieldRedactor, pileSvc *piles.Service,
) (lua.ReadDeps, error) {
	host, err := b.hostConfigFor(stateKV)
	if err != nil {
		return lua.ReadDeps{}, err
	}
	w := b.worlds
	return lua.ReadDeps{
		VisibleReader: scriptEntityReader(st, d, redactor, w, historySchema(b.meta)),
		Tracer:        scriptTracer(tr, st, d, redactor, w),
		Searcher:      searcher,
		Meta:          b.meta,
		ProjectRoot:   b.cfg.Paths.Root,
		Files:         b.cfg.projectFiles(),
		Host:          host,
		World:         w.DefaultWorld(),
		Piles:         pileReaderFor(pileSvc),
		MailBranding:  mailbrand.Source{Config: b.cfg.configLoader(), KV: stateKV},
		Seams:         b.luaSeams(),
	}, nil
}

// backendOverrides are the services a recipe supplies because they come from
// something only that recipe holds — today, a database handle it opened.
//
// A struct rather than more parameters on [assemble]: every field is
// optional, they arrive together from one recipe, and appending a third
// positional nil to four call sites is how a signature becomes unreadable.
// The zero value means "derive everything from the filesystem", which is what
// the fs, memory and postgres recipes pass.
type backendOverrides struct {
	// migState replaces the file-backed migration record (TKT-XCJ0Y2).
	// Supplied by the database recipes so a tenant's position lives with its
	// data; nil selects the committed-file backend.
	migState datamigration.StateStore
	// stateKV replaces the filesystem state store. Supplied for the same
	// reason and from the same handle: state written beside the database
	// rather than inside it would be left behind when the file is shipped.
	stateKV state.KV

	// commentStore replaces the filesystem comment store (TKT-OGTVJW).
	//
	// Supplied by the database recipes from the handle they already own, for
	// two different reasons. Postgres NEEDS it: filecomments is node-local, so
	// under the multi-process deployment docs/postgres-backend.md documents, a
	// comment posted through one node is invisible to every other. SQLite wants
	// it so commentary travels with rela.db, the same call versioning made.
	//
	// Nil leaves the filesystem backend in place, which is correct for the fs,
	// memory and desktop tiers.
	commentStore comments.Store

	// channelStore replaces the file channel store. Supplied by the sqlite
	// recipe so channels travel with rela.db, for the reason comments do.
	// Postgres needs no override: storeChannelsFor finds the pool through
	// the store, which also serves a multi-tenant assembly.
	channelStore channels.Store

	// flowRuns replaces the KV run store. Supplied by the sqlite recipe so
	// runs travel with rela.db; postgres finds its pool through the store.
	flowRuns flowrun.Store

	// auditLog is the audit log in the recipe's database. Supplied by the
	// sqlite recipe so the log travels with rela.db; postgres finds its pool
	// through the store.
	auditLog *sqlaudit.Log

	// recordStore replaces the file record store. Supplied by the sqlite
	// recipe so records travel with rela.db; postgres finds its pool through
	// the store.
	recordStore records.Store

	// schedulerState replaces the state.KV-backed scheduler run-state
	// (BUG-TKL08E). Supplied by the postgres recipe, whose job queue is
	// durable and shared: a run queued by one process may execute on
	// another, so its record must live where both can see it. Nil selects
	// kvstate over the state store, which is right for every tier whose
	// queue is in-process.
	schedulerState schedulerstate.Store

	// storeSchema applies a reloaded metamodel to the store the recipe
	// opened. Supplied by the fs recipe, whose store refuses writes of
	// undeclared types; nil for the database recipes, whose stores keep
	// any type.
	storeSchema storeSchemaRefresher
}

// tracerAndTemplater builds the tracer over st, titling nodes in world, and
// the project's templater.
func tracerAndTemplater(
	st store.Store, world store.WorldScope, cfg Config,
) (tracer.Tracer, templating.Templater, error) {
	tr, err := tracer.New(st, world)
	if err != nil { // coverage-ignore: invariant: the store is built and the default world is set
		return nil, nil, fmt.Errorf("appbuild: tracer: %w", err)
	}
	templater, err := newTemplater(cfg)
	if err != nil {
		return nil, nil, err
	}
	return tr, templater, nil
}

// assemble builds the services bundle from an opened store.
//
// Overrides are passed in rather than derived here because they come from a
// database handle that belongs to the recipe that opened it, and assemble is
// deliberately build-agnostic.
//
// assemble first gives base the database audit sink (see [withSQLAudit]),
// and closes a sink it created when assembly fails.
func assemble(
	base *SharedBase, st store.Store, searcher search.Searcher,
	visible search.VisibleSearcher, searchCloser io.Closer,
	overrides backendOverrides,
) (*Services, error) {
	base, abandonSink, err := withSQLAudit(base, st, overrides)
	if err != nil {
		return nil, err
	}
	svc, err := assembleServices(base, st, searcher, visible, searchCloser, overrides)
	abandonSink(err)
	return svc, err
}

// assembleServices is [assemble] once base carries its audit sink.
func assembleServices(
	base *SharedBase, st store.Store, searcher search.Searcher,
	visible search.VisibleSearcher, searchCloser io.Closer,
	overrides backendOverrides,
) (svc *Services, retErr error) {
	cfg := base.cfg

	visible, err := resolveVisibleSearcher(visible, searcher, st)
	if err != nil {
		return nil, err
	}

	warnUndeclaredFaces(st, base.meta, base.cfg.Paths.Root)
	resolvedACL, aclDeclarative, fieldPol, err := resolveACLAndFieldPolicy(base, st, &overrides)
	if err != nil {
		return nil, err
	}

	tr, templater, err := tracerAndTemplater(st, base.worlds.DefaultWorld(), cfg)
	if err != nil {
		return nil, err
	}
	cfgLoader := cfg.configLoader()
	tw, err := BuildTransitionWiring(base.meta, st, resolvedACL)
	if err != nil {
		return nil, fmt.Errorf("compile transitions: %w", err)
	}
	computedSet, err := compileDerived(base.meta, base.clock())
	if err != nil {
		return nil, err
	}

	versions, sweep, err := versioningFor(st, base.meta)
	if err != nil {
		return nil, err
	}

	// A recipe-supplied state store wins over the per-backend one, which wins
	// over the filesystem. Same precedence as the config loader, and for the
	// same reason.
	backendKV := overrides.backendKV(st)
	migState, err := buildMigState(cfg.FS, cfg.Paths, overrides.migState, backendKV)
	if err != nil {
		return nil, err
	}

	stateKV, aliases, jobQueue, err := buildRuntimeServices(cfg.FS, cfg.Paths, base, backendKV)
	// coverage-ignore-start: defensive: entitymanager.New only errors on a nil required dep
	// (Store/Meta/Templater/Audit/ACL/Transitions);
	// assemble supplies all of them non-nil (Audit validated in Config.validate, Transitions is Compile's non-nil Set,
	// resolvedACL is never nil)
	if err != nil {
		return nil, err
	}
	// buildRuntimeServices STARTS the job queue (worker pool; on postgres a
	// connection pool too), so every error path below this point must stop it.
	// Boot could get away without this — a failed boot exits the process — but
	// assembly is now also a RELOAD path (TKT-NU247U): a schema that loads yet
	// fails to assemble would otherwise leak one queue per save. The same
	// holds for a new realtime Local, whose hint sender runs from the start.
	//
	// Before automation: add_to_pile actions push through refs.piles.
	refs, err := buildRefHolders(base, st, overrides, aclDeclarative, fieldPol.redactor, resolvedACL, stateKV)
	defer func() { abandonFailedAssembly(base, jobQueue, refs.realtimeLocal, retErr) }()
	if err != nil {
		return nil, err
	}
	autoJobs, autoEngine, cascadeRunner, err := buildAutomationWithJobs(base, st, stateKV, jobQueue, &refs)
	if err != nil {
		return nil, err
	}

	// Build the static lua read deps once — the ScriptRunner (automation
	// cascades) is constructed with these.
	readDeps, err := base.cascadeReadDeps(st, tr, searcher, stateKV, aclDeclarative, fieldPol.redactor, refs.piles)
	if err != nil {
		return nil, err
	}

	schedState := overrides.schedulerState
	if schedState == nil {
		if schedState, err = kvstate.New(stateKV); err != nil {
			return nil, err
		}
	}
	// coverage-ignore-end

	// Upstream's parameter order (readDeps after cascadeRunner) with the
	// comment fanout wrapping the alias rewriter.
	attachLocker := base.attachmentLocker(st)
	fanout := refs.aliasFanout(st, aliases, autoJobs)
	mgr, err := buildEntityManager(base, st, fanout, templater,
		resolvedACL, autoEngine, cascadeRunner, readDeps, pileWriterFor(refs.piles), versions, tw, computedSet,
		attachLocker, fieldPol.gate, refs.guardInputs(), reservedIDs(refs.proposalStore, base.clock()))
	// coverage-ignore-start: defensive: buildStateKV only errors when NewRootedFS fails on a non-empty CacheDir, which
	// requires filepath.Abs to
	// fail — unreachable with valid inputs (see the scupper in buildStateKV)
	if err != nil {
		return nil, err
	}
	// coverage-ignore-end

	val, err := newUngatedValidator(base, st, readDeps)
	if err != nil {
		return nil, err
	}

	// Reconcile the derived schema (the database builds; a no-op elsewhere):
	// derive query and list indexes from app.yaml (both), and on
	// postgres synthesize the metamodel's `unique: true` properties into
	// partial unique indexes so uniqueness is enforced atomically, publishing
	// the current unique pairs so a violation can be attributed to a property
	// (TKT-3Q0GP1).
	// Failures degrade to warnings — a derived-schema problem never fails boot.
	//
	// STORE-OPEN ONLY, skipped on re-assembly. `pgstore.Store.Reconcile` is
	// documented boot-only and says re-reconciling on a live reload "needs its
	// own debounce/lock policy for issuing DDL off a file watcher" — that
	// policy does not exist, so a reload must not issue DDL. Two things would
	// go wrong if it did: CREATE/DROP INDEX on every editor autosave, and a
	// metamodel saved mid-edit that still parses but has lost a `unique:`
	// declaration would DROP the live index (desired-state reconciliation
	// treats absent as delete). A `unique:` added without a restart stays
	// enforced by the application scan; `rela db reconcile` applies it.
	if !base.reassembly {
		reconcileDerivedSchemaIfSupported(context.Background(), st, base, cfgLoader)
	}

	// Evaluate the data-migration gate (adopt compatible schema-shape
	// changes, warn on incompatible ones) and start the drift GC sweep
	// (TKT-0C57FS). Never fails boot; the stop func is torn down in Close —
	// per-assembled, like the search closer.
	background := startBackgroundServices(
		base, st, stateKV, migState, cfgLoader, versions, &refs, mgr, jobQueue, readDeps.Host)
	defer func() {
		if retErr != nil {
			background.stop()
		}
	}()
	assembled := newServices(
		base, st, background, searcher, visible, searchCloser, mgr, tr, val,
		templater, cfgLoader, stateKV, migState, jobQueue, aliases, refs.comments, versions,
		resolvedACL, aclDeclarative, fieldPol, schedState, overrides,
	)
	assembled.tokens = buildTokens(context.Background(), base, st, backendKV, readDeps.Host, attachLocker)
	return finishAssembly(assembled, attachLocker, autoJobs, autoEngine, refs, sweep)
}

// backendKV returns the recipe-supplied state store, or the per-backend one
// when the recipe supplies none.
func (o backendOverrides) backendKV(st store.Store) state.KV {
	if o.stateKV != nil {
		return o.stateKV
	}
	return stateKVFor(st)
}

// versioningFor derives the store's versioning service and builds, without
// starting, its reconciliation sweep.
//
// Content versioning is a separate injected service (pgstore and
// sqlitestore; nil on the fs/memory builds, which have no versioning store —
// fsstore uses git), NOT a store capability the manager type-asserts. It is
// derived once and threaded into the recorders and the Services bundle.
//
// The sweep is started only in finishAssembly, after the last step that can
// fail: an unstarted sweep holds no goroutine, so no error path in assemble
// needs to stop it.
func versioningFor(st store.Store, meta *metamodel.Metamodel) (store.VersionService, versionSweep, error) {
	sweep, err := newVersionSweep(st, meta)
	if err != nil {
		return nil, nil, err
	}
	return versionServiceFor(st), sweep, nil
}

// versionSweep is what assembly needs from a backend's version-reconciliation
// sweep: start it once the Services is complete, stop it at teardown. The
// sweep captures create/update versions for settled rows; rename and delete
// are captured synchronously by the entitymanager hook.
//
// Declared here, at the consumer, so this build-agnostic file names no
// backend; each versioning build's newBackendVersionSweep returns its own
// concrete sweep through it.
type versionSweep interface {
	Start()
	Stop()
}

// finishAssembly sets what newServices cannot take as a constructor input,
// connects the background-action scheduler, whose job handler needs the
// finished services, and then starts the version sweep.
//
// Nil: sweep is accepted and means the store has no sweep.
func finishAssembly(
	s *Services, attachLocker lock.Locker, autoJobs *automationJobs, engine *triggers.Engine, refs refHolders,
	sweep versionSweep,
) (*Services, error) {
	s.attachLocker = attachLocker
	s.piles, s.pileStore = refs.piles, refs.pileStore
	s.proposals = refs.proposalStore
	s.leases, s.leaseShared = refs.leases, refs.leaseShared
	s.records, s.recordStore = refs.records, refs.recordStore
	s.channels = refs.channels
	// Before the flow engine, whose job runner runs llm actions through it.
	newScriptHolders(s)
	flowEngine, flowAs, err := buildFlowEngine(s, refs.flowRuns)
	if err != nil {
		return nil, fmt.Errorf("flows: %w", err)
	}
	s.flowEngine = flowEngine
	refs.flowStarts.setEngine(flowEngine, s.aclDeclarative, flowAs)
	refs.flowEvents.setEngine(flowEngine, s.aclDeclarative, flowAs)
	// Built, not started: the host starts it (see RunFlowWorker).
	if s.flowWorker, err = buildFlowWorker(s.base, s.store, flowEngine); err != nil {
		return nil, fmt.Errorf("flows: %w", err)
	}
	s.idpRoles = refs.idpRoles
	// The channel service promotes through the entity manager, so it is
	// built once the manager exists.
	svc, err := buildRealtimeService(
		s.base, s.store, refs, s.entityManager, s.aclDeclarative, s.fieldReads, s.acl, s.audit)
	if err != nil {
		return nil, err
	}
	s.channelService, s.realtimeLocal, s.dueWake = svc, refs.realtimeLocal, refs.dueWake
	if s.channelHints = refs.channelHints; s.channelHints != nil && refs.hintEndpoint != nil {
		s.hintAttach = s.channelHints.attach(refs.hintEndpoint)
	}
	tags, err := buildVersionTags(s)
	if err != nil {
		return nil, err
	}
	s.versionTags = tags
	if s.proposing, err = ProposalsThrough(s, s.entityManager); err != nil {
		return nil, err
	}
	// The realtime outputs runner writes through the manager the channel
	// service uses; background llm actions rebuild their user through it.
	outputs, err := newManagerOutputs(
		s.entityManager, s.store, s.meta, txChannelsFor(s.store, refs.channels), s.aclDeclarative, servicesClock(s))
	if err != nil {
		return nil, err
	}
	s.llmIdentity = outputs
	if q := automationJobQueue(s.base, s.jobQueue); q != nil {
		if regErr := registerLLMActionJobs(q, s.llmActions, outputs, s.stateKV); regErr != nil {
			return nil, regErr
		}
		s.llmActionQueue = q
	}
	if bindErr := autoJobs.bind(servicesJobRunner{s}, engine); bindErr != nil {
		return nil, bindErr
	}
	// Built, not started: the host starts it (see RunRealtimeWorker).
	if s.realtimeWorker, err = buildRealtimeWorker(s.base, s.store, s.stateKV, refs, outputs); err != nil {
		return nil, err
	}
	// Last, so a failed assembly never leaves a ticker or sweep running.
	s.recordRetentionStop = startRecordRetention(s.records, s.jobQueue,
		envDuration("RELA_RECORD_RETENTION_INTERVAL", defaultRecordRetentionInterval))
	if sweep != nil {
		s.versionSweep = sweep
		sweep.Start()
	}
	s.realtimeRecordsStop = s.realtime.watchTypeRecords(refs.channels)
	return s, nil
}

// buildAutomationWithJobs builds the automation engine and cascade runner
// together with the background-action scheduler the runner hands work to.
// The scheduler needs the state store and job queue, so this runs after
// buildRuntimeServices.
func buildAutomationWithJobs(
	base *SharedBase, st store.Store, kv state.KV, q jobs.Queue, refs *refHolders,
) (*automationJobs, *triggers.Engine, *autocascade.Runner, error) {
	autoJobs, err := newAutomationJobs(base.triggers, kv, st, automationJobQueue(base, q))
	if err != nil {
		return nil, nil, nil, err
	}
	// Errors only on a nil Engine, which buildAutomation never produces.
	autoEngine, cascadeRunner, err := buildAutomation(
		base.meta, base.triggers, st, autoJobs, cascadePiles(refs.piles), base.clock(), base.UserEntityType())
	if err != nil { // coverage-ignore: defensive: see above
		return nil, nil, nil, err
	}
	refs.commentTriggers.bind(autoEngine, cascadeRunner, st)
	return autoJobs, autoEngine, cascadeRunner, nil
}

// automationJobQueue is the queue background automation actions use, or
// nil for foreground delivery.
func automationJobQueue(base *SharedBase, q jobs.Queue) jobs.Client {
	if !base.opts.backgroundAutomationJobs {
		return nil
	}
	return q
}

// newServices bundles the assembled collaborators into the Services value.
// It is pure field assignment, split out of assemble so that function stays
// within its length budget: the bundle grows with every new collaborator,
// and that growth should not push the assembly logic over the limit.
func newServices(
	base *SharedBase, st store.Store, background backgroundServices,
	searcher search.Searcher, visible search.VisibleSearcher, searchCloser io.Closer,
	mgr *entitymanager.Manager, tr tracer.Tracer, val validator.Validator,
	templater templating.Templater, cfgLoader config.Loader, stateKV state.KV,
	migState datamigration.StateStore, jobQueue jobs.Queue, aliases *caldavalias.Service, commentSvc *comments.Service,
	versions store.VersionService, resolvedACL acl.ACL, aclDeclarative *acl.Declarative,
	fields fieldPolicy, schedState schedulerstate.Store, overrides backendOverrides,
) *Services {
	cfg := base.cfg
	return &Services{
		overrides:          overrides,
		base:               base,
		sqlAudit:           base.sqlAudit,
		gcStop:             background.gcStop,
		reevaluateDataGate: background.reevaluateGate,
		softDeleteStop:     background.softDeleteStop,
		mailStop:           background.mailStop,
		mail:               background.mail,
		host:               background.host,
		fs:                 cfg.FS,
		paths:              cfg.Paths,
		meta:               base.meta,
		worlds:             base.worlds,
		store:              st,
		versions:           versions,
		searcher:           searcher,
		visibleSearcher:    visible,
		userState:          newUserState(st, stateKV),
		entityManager:      mgr,
		tracer:             tr,
		validator:          val,
		templater:          templater,
		cfgLoader:          cfgLoader,
		stateKV:            stateKV,
		migState:           migState,
		schedulerState:     schedState,
		jobQueue:           jobQueue,
		caldavAliases:      aliases,
		comments:           commentSvc,
		scriptEngine:       cfg.ScriptEngine,
		searchCloser:       searchCloser,
		acl:                resolvedACL,
		aclDeclarative:     aclDeclarative,
		aclPolicy:          base.aclPolicy,
		realtime:           base.realtime,
		audit:              cfg.Audit,
		fieldReads:         fields.redactor,
		flowEdits:          fields.flowEdits,
	}
}

// versionRecorder adapts a store.VersionWriter to the entitymanager's
// consumer-side VersionRecorder. It exists only to keep entitymanager depending
// on its own narrow interface rather than on store.VersionWriter directly.
type versionRecorder struct {
	w store.VersionWriter
}

// coverage-ignore-start: postgres-only: versionRecorder is only constructed by versionRecorderFor with a non-nil
// VersionService, which
// versionServiceFor supplies only in the postgres build; the default/memory build returns nil so this method is never
// wired
func (r versionRecorder) RecordVersion(ctx context.Context, v store.VersionInput) error {
	return r.w.WriteVersion(ctx, v)
}

// coverage-ignore-end

// versionRecorderFor returns a synchronous version recorder when a versioning
// service is wired (pgstore), or nil when none is (fsstore/memstore — where the
// entitymanager's version hook then no-ops). vs is the injected version service
// (an untyped nil on non-versioning builds); a nil service yields a nil recorder
// so the manager's nil check works. Takes the service rather than type-asserting
// the store — versioning is a separate injected concern, not a store capability.
func versionRecorderFor(vs store.VersionService) entitymanager.VersionRecorder {
	if vs == nil {
		return nil
	}
	return versionRecorder{w: vs} // coverage-ignore: postgres-only: vs is non-nil only in the postgres build
	// (versionServiceFor returns nil in default/memory builds), so this non-nil return is unreachable here
}

// relationVersionRecorder adapts a store.RelationVersionWriter to the
// entitymanager's consumer-side RelationVersionRecorder. RecordID is passed on;
// when it is 0 the store resolves the surrogate lineage id from the composite
// key at write time (correct for the synchronous pre-delete / post-rename
// capture) — the
// key includes FromFace, so a state-tailed edge resolves to its OWN lineage
// rather than the default tail's (TKT-JAROC3).
type relationVersionRecorder struct {
	w store.RelationVersionWriter
}

// coverage-ignore-start: postgres-only: relationVersionRecorder is only constructed by relationVersionRecorderFor with
// a non-nil
// VersionService, supplied only in the postgres build; the default/memory build returns nil so this method is never
// wired
func (r relationVersionRecorder) RecordRelationVersion(
	ctx context.Context, v entitymanager.RelationVersionRecord,
) error {
	return r.w.WriteRelationVersion(ctx, store.RelationVersionInput{
		RecordID:      v.RecordID,
		Key:           entity.RelationKey{From: v.From, FromFace: v.FromFace, Type: v.Type, To: v.To},
		Op:            v.Op,
		PrevFrom:      v.PrevFrom,
		PrevTo:        v.PrevTo,
		Content:       v.Content,
		Properties:    v.Properties,
		SchemaHash:    v.SchemaHash,
		Projection:    v.Projection,
		PrincipalUser: v.PrincipalUser,
		PrincipalTool: v.PrincipalTool,
		TriggeredBy:   v.TriggeredBy,
		Proposal:      v.Proposal,
	})
}

// RelationRecordID satisfies entitymanager.RelationLineageReader through the
// version store's own accessor, when it has one (pgstore and sqlitestore do).
func (r relationVersionRecorder) RelationRecordID(ctx context.Context, k entity.RelationKey) (int64, error) {
	ids, ok := r.w.(interface {
		RelationRecordID(ctx context.Context, k entity.RelationKey) (int64, error)
	})
	if !ok {
		return 0, nil
	}
	return ids.RelationRecordID(ctx, k)
}

// coverage-ignore-end

// relationVersionRecorderFor mirrors versionRecorderFor for relation versions.
func relationVersionRecorderFor(vs store.VersionService) entitymanager.RelationVersionRecorder {
	if vs == nil {
		return nil
	}
	return relationVersionRecorder{w: vs} // coverage-ignore: postgres-only: vs is non-nil only in the postgres build
	// (versionServiceFor returns nil in default/memory builds), so this non-nil return is unreachable here
}

// (newVersionSweep is defined per build tag: in versionsweep_shared.go for the
// postgres and sqlite builds, over a newBackendVersionSweep in each recipe's
// own versionsweep_<backend>.go, and in versionsweep_nosweep.go, where every
// other build has no sweep. That keeps this build-agnostic file free of any
// backend import. assemble calls it above.)

// jobQueueShutdownTimeout bounds how long [Services.Close] waits for the job
// queue to stop. A queue that will not drain must not wedge process shutdown.
//
// Build-agnostic on purpose: both tiers get the same shutdown budget, so it
// lives here rather than once per build-tagged jobqueue_*.go file.
const jobQueueShutdownTimeout = 5 * time.Second

// CloseAssembly stops the resources this Services started during its own
// [SharedBase.Assemble] — the mail worker, the data-migration GC sweep, the
// version-reconciliation sweep and the background-job queue — and leaves the
// store and search backend running.
//
// It exists for ONE caller shape: a host that re-assembles a base against a
// store it already owns, and must retire the superseded Services without
// tearing down the store underneath the new one. The MCP schema hot-reload
// (TKT-NU247U) is that caller — every Assemble starts a fresh job queue with
// its own worker pool (on postgres, a second connection pool and a LISTEN
// connection too), so reloading without this would leak one per schema edit.
//
// It is NOT a lighter Close. The store and searcher outlive this call by
// design, so a caller that owns them must still close them separately —
// [Services.Close] on the LAST assembled Services does that, and running both
// is safe because each runs its teardown exactly once.
//
// Safe to call repeatedly, and concurrently with Close: the shared sync.Once
// runs the teardown exactly once. Calling Close after CloseAssembly still
// closes the store and search backend.
//
// It is NOT safe against a concurrent [Services.Scheduler] — the teardown
// clears the queue handle, and that field carries no lock. Retire an assembly
// only once nothing is reaching for its background services.
func (s *Services) CloseAssembly() {
	s.assemblyCloseOnce.Do(s.stopBackgroundServices)
}

// stopBackgroundServices stops the per-assembly background workers. Shared by
// [Services.Close] and [Services.CloseAssembly] so the two teardown paths
// cannot drift on WHICH services count as per-assembly — the distinction the
// whole seam rests on.
//
// Mail goes first: the worker may still be delivering and its drain is
// bounded, so stopping it before anything else gives in-flight sends their
// best chance without risking a hung shutdown.
func (s *Services) stopBackgroundServices() {
	// First: a tick writes entities, and those writes reach the services
	// below.
	if s.flowWorker != nil {
		s.flowWorker.stop()
	}
	if s.mailStop != nil {
		s.mailStop()
		s.mailStop = nil
	}
	if s.gcStop != nil {
		s.gcStop()
		s.gcStop = nil
	}
	if s.softDeleteStop != nil {
		s.softDeleteStop()
		s.softDeleteStop = nil
	}
	if s.recordRetentionStop != nil {
		s.recordRetentionStop()
		s.recordRetentionStop = nil
	}
	if s.versionSweep != nil {
		s.versionSweep.Stop()
		s.versionSweep = nil
	}
	if s.realtimeRecordsStop != nil {
		s.realtimeRecordsStop()
		s.realtimeRecordsStop = nil
	}
	if s.realtimeWorker != nil {
		s.realtimeWorker.stop()
	}
	if s.jobQueue != nil {
		closeJobQueue(s.jobQueue)
		s.jobQueue = nil
	}
	// Last: the workers above may still have written to a channel.
	retireChannelHints(s)
}

// abandonFailedAssembly stops what a failed assembly (err set) started
// before it failed: the job queue, and a realtime Local it made rather than
// took from a predecessor.
//
// Nil: q and l are accepted (nothing to stop).
func abandonFailedAssembly(base *SharedBase, q jobs.Queue, l *realtime.Local, err error) {
	if err == nil {
		return
	}
	closeJobQueue(q)
	stopNewLocalOnError(base, l, err)
}

// closeJobQueue stops q within the shutdown budget. Shared by the teardown
// path and by assemble's error path, so a queue is never dropped un-closed.
//
// Nil: accepted (no-op).
func closeJobQueue(q jobs.Queue) {
	if q == nil {
		return
	}
	// Bounded: a queue that will not drain must not wedge shutdown.
	ctx, cancel := context.WithTimeout(context.Background(), jobQueueShutdownTimeout)
	defer cancel()
	if err := q.Close(ctx); err != nil {
		slog.Warn("appbuild: failed to close job queue", "error", err)
	}
}

// Close releases resources held by Services: the per-assembly background
// services first, then the audit sink (which still needs the database), then
// the store (so any in-flight observer callbacks complete), then the search
// backend, which also closes the database.
//
// The job queue is now drained BEFORE the store closes, where it used to be
// closed after. That ordering is the safer one on its own merits — a job
// handler may read or write the store, and draining first means a worker
// cannot be left running against a closed one — and it is what lets
// [Services.CloseAssembly] share this teardown.
//
// Safe to call repeatedly and from multiple goroutines; the close
// sequence runs exactly once. Subsequent calls return the same nil
// (no errors are returned from the close path today — store close
// failures are slog.Warn'd).
func (s *Services) Close() error {
	s.closeOnce.Do(func() {
		// Shared with CloseAssembly, and guarded by its own sync.Once, so a
		// Close following a CloseAssembly does not stop these twice.
		s.assemblyCloseOnce.Do(s.stopBackgroundServices)

		// After the queue drained, so no job handler still records a run.
		// Never fails on either backend; it only marks the store closed.
		if s.schedulerState != nil {
			_ = s.schedulerState.Close()
		}

		// After every writer of audit records, and before searchCloser,
		// which closes the database that the sink writes its queue to.
		// The sink is shared along a reassembly chain, like realtimeLocal,
		// so it closes here and not in CloseAssembly.
		if s.sqlAudit != nil {
			if err := s.sqlAudit.Close(); err != nil {
				slog.Warn("appbuild: closing the audit sink failed", "error", err)
			}
		}

		if s.store != nil {
			if lc, ok := s.store.(store.Lifecycle); ok {
				// coverage-ignore-start: defensive: fsstore/memstore Close does not return an error under normal test
				// conditions, so this warn-on-close-
				// error branch is unreachable
				if err := lc.Close(); err != nil {
					slog.Warn("appbuild: failed to close store", "error", err)
				}
				// coverage-ignore-end
			}
		}
		if s.searchCloser != nil {
			_ = s.searchCloser.Close()
			s.searchCloser = nil
		}
		// Neither backend fails on close; pglease leaves the pool to its owner.
		if s.leaseShared.store != nil {
			_ = s.leaseShared.store.Close()
		}
		if s.realtimeLocal != nil {
			s.realtimeLocal.Stop()
		}
		if s.onClose != nil {
			s.onClose()
		}
	})
	return s.closeErr
}

// buildJobQueue builds the background-job queue for this build.
//
// jobQueueFor is the per-tier choice: an ephemeral in-process queue by default,
// a durable PostgreSQL-backed one under the postgres tag. Every assembled
// Services gets one — a nil queue would surface as a panic at an enqueue site
// rather than as a wiring error here.
//
// Called once per assembled Services, which in every current entry point means
// once per process (see cmd/rela-server, cmd/rela-desktop, the CLI commands).
// The queue owns a worker pool, and on postgres a connection pool, so it is a
// process-scoped resource — not something to build per request.
//
// KNOWN COST: this is EAGER, and the scheduler is currently the only consumer
// of SchedulerWorkspace.Jobs. So every short-lived CLI command (show, list, trace, …)
// builds and starts a queue it never enqueues to. On the default build that is
// cheap (~14µs and a few goroutines); on the postgres build it is not — the durable
// job queue runs a schema-migration check and opens a SECOND connection pool before
// Start adds a LISTEN connection and its workers, all on the startup path of a
// command that may only be reading one entity.
//
// Deliberately not made lazy here: deferring construction to the first Jobs()
// call would move queue-construction errors from wiring time to first use,
// which is a change to the accessor's contract rather than an optimization.
// Worth doing if postgres CLI startup latency becomes a complaint.
func buildJobQueue(base *SharedBase) (jobs.Queue, error) {
	q, err := jobQueueFor(base)
	if err != nil {
		return nil, fmt.Errorf("appbuild: build job queue: %w", err)
	}
	// Started here rather than left to the first producer. An unstarted queue
	// rejects every Enqueue with jobs.ErrNotStarted, so handing one out from
	// SchedulerWorkspace.Jobs would be a trap: the accessor would look wired while
	// every call through it failed.
	//
	// Handlers registered after Start still work — the dispatcher resolves
	// them per job — so this does not constrain when subsystems register.
	if err := q.Start(context.Background()); err != nil {
		return nil, fmt.Errorf("appbuild: start job queue: %w", err)
	}
	return q, nil
}

// buildRuntimeServices builds the per-assembly runtime services that are not
// derived from the store's contents: the state store, the CalDAV alias service
// riding on it, and the background-job queue.
//
// Grouped into one call so assemble reads as composition rather than a run of
// near-identical build-and-check blocks.
func buildRuntimeServices(
	fs storage.FS, paths *project.Context, base *SharedBase, backendKV state.KV,
) (state.KV, *caldavalias.Service, jobs.Queue, error) {
	stateKV, aliases, err := buildStateAndAliases(fs, paths, backendKV)
	if err != nil {
		return nil, nil, nil, err
	}
	jobQueue, err := buildJobQueue(base)
	if err != nil {
		return nil, nil, nil, err
	}
	return stateKV, aliases, jobQueue, nil
}

// buildStateAndAliases builds the per-user state store and the CalDAV alias
// service that rides on it.
//
// The alias service is its own injected concern (like the version service),
// not a store capability. Both are built BEFORE the entitymanager because its
// rename/delete hooks take the alias service: only the write choke-point knows
// old->new, so an alias rewrite has to ride along with the write.
//
// backendKV, when non-nil, is a store-backed state store (pgstore's — see
// stateKVFor) and wins over the filesystem. That is what makes the render
// cache, user settings, the operator logo and the CalDAV alias table shared by
// every process serving a schema instead of node-local (TKT-VC27L3). It is nil
// on the fs/memory builds, where a project IS one directory on one machine and
// the filesystem is the right home.
func buildStateAndAliases(
	fs storage.FS, paths *project.Context, backendKV state.KV,
) (state.KV, *caldavalias.Service, error) {
	stateKV := backendKV
	if stateKV == nil {
		var err error
		stateKV, err = buildStateKV(fs, paths)
		if err != nil {
			return nil, nil, err
		}
	}
	aliases, err := caldavalias.New(context.Background(), stateKV)
	if err != nil {
		// A corrupt alias table must NOT be fatal here.
		//
		// This runs on EVERY appbuild path — `rela list`, `analyze`, the MCP
		// server, the desktop app — the vast majority of which never serve
		// CalDAV. Failing hard meant a truncated file in the gitignored cache
		// dir killed every command on a project with no `caldav:` block at all,
		// citing a subsystem the user had never enabled.
		//
		// The fail-loud reasoning (caldavalias.ErrCorrupt) is still right where
		// it applies: starting CalDAV with an empty table makes every synced
		// client re-create its entries as new entities, doubling a user's list.
		// That check now lives at the serving boundary — registerCalDAVRoutes
		// refuses to mount without a healthy table — so the failure lands on
		// the path that can actually cause the damage.
		// Name the right location: with a database-backed state store the
		// aliases are a row, not a file, and pointing an operator at a path
		// that does not exist would send them hunting for the wrong thing.
		location := filepath.Join(paths.CacheDir, "caldav", "aliases.json")
		if backendKV != nil {
			location = "database state store, key caldav/aliases.json"
		}
		slog.Warn("caldav alias table unreadable; CalDAV will refuse to serve. "+
			"Clear it to start fresh (synced clients will re-create their entries).",
			"location", location,
			"error", err)
		return stateKV, nil, nil
	}
	return stateKV, aliases, nil
}

// buildStateKV returns a state.KV rooted at paths.CacheDir, or a
// sentinel-error KV when the cache dir is unavailable.
//
// Workspace.State() panicked on a malformed cache path because
// workspace was a process-singleton; appbuild is constructed per
// project on a long-running desktop, so an invalid cache dir bubbles
// up as a New() error that LoadProject can surface to the UI instead
// of crashing the host.
func buildStateKV(fs storage.FS, paths *project.Context) (state.KV, error) {
	if fs == nil || paths == nil || paths.CacheDir == "" {
		return nopKV{}, nil
	}
	rfs, err := storage.NewRootedFS(fs, paths.CacheDir)
	// coverage-ignore-start: defensive: NewRootedFS only errors on nil fs / empty root / filepath.Abs failure; fs and a
	// non-empty CacheDir are
	// guaranteed by the guard above, and filepath.Abs does not fail for these inputs
	if err != nil {
		return nil, fmt.Errorf("build state KV: invalid root %q: %w", paths.CacheDir, err)
	}
	// coverage-ignore-end
	return state.NewFSKV(rfs), nil
}

// nopKV is the fallback state.KV used when no cache directory is
// available. Get returns [os.ErrNotExist] so callers that treat
// missing-key as a normal state (e.g. scheduler reading a never-set
// last-run timestamp) continue to work; Put/Delete silently no-op.
//
// This deliberately differs from workspace.nopState (which returned
// "no repository configured" from every method): scheduler-style
// state callers expect missing-key to be silent, not a hard error.
// A "no backend" condition is the same as an empty backend from the
// caller's point of view.
type nopKV struct{}

func (nopKV) Get(context.Context, string) ([]byte, error) { return nil, os.ErrNotExist }
func (nopKV) Put(context.Context, string, []byte) error   { return nil }
func (nopKV) Delete(context.Context, string) error        { return nil }

// newUngatedValidator is the operator- and system-trust validator over the
// raw store. It fails when base's worlds cannot pick a `per: entity` row.
func newUngatedValidator(base *SharedBase, st store.Store, deps lua.ReadDeps) (*validator.GenericValidator, error) {
	rows, err := entityRowPicker(base.worlds, base.meta)
	if err != nil { // coverage-ignore: invariant: base.worlds was compiled from base.meta
		return nil, fmt.Errorf("validator: %w", err)
	}
	return validator.New(st, base.meta, deps, ungatedBinder(base.meta, st), rows)
}

// ungatedBinder answers `related(...)` against the raw store, for the
// operator- and system-trust paths. It cannot fail: meta and st are required
// by every caller before it gets here.
func ungatedBinder(meta *metamodel.Metamodel, st store.Store) *relresolve.Binder {
	b, err := relresolve.NewStoreBinder(meta, relresolve.Ungated, store.ReadsView(st))
	if err != nil {
		// coverage-ignore: invariant: meta and st are non-nil at every call site
		panic(err)
	}
	return b
}

// newValidator builds the principal-bound validator of [Services.GatedReads].
// Its traversals go through gate, the same tier as reader.
func newValidator(
	reader lua.EntityReader, meta *metamodel.Metamodel, deps lua.ReadDeps, gate relresolve.Gate, st store.Store,
	rows validator.EntityRowPicker,
) validator.Validator {
	b, err := relresolve.NewStoreBinder(meta, gate, st)
	if err == nil {
		var v *validator.GenericValidator
		if v, err = validator.New(reader, meta, deps, b, rows); err == nil {
			return v
		}
	}
	// coverage-ignore: invariant: every argument is non-nil at the one call site
	panic(err)
}

func (v metamodelView) Variants(entityType string) ([]string, bool) {
	return metamodel.VariantsOf(v.m, entityType)
}
