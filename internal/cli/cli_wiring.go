package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/analysis"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/attachment"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/datamigration"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/realtime"
	"github.com/Sourcehaven-BV/rela/internal/reconclient"
	"github.com/Sourcehaven-BV/rela/internal/renametype"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/state"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/templating"
	"github.com/Sourcehaven-BV/rela/internal/tokenstore"
	"github.com/Sourcehaven-BV/rela/internal/tracer"
	"github.com/Sourcehaven-BV/rela/internal/validator"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// readServices is the read-only capability bundle CLI commands bind to.
// Plain fields, no methods — the same shape as lua.ReadDeps. A command
// that only queries the graph takes *readServices in its Run signature;
// kong injects the bound instance.
type readServices struct {
	Store store.Store
	// Versions is the content-versioning service (history, restore, purge), a
	// pgstore-only injected concern — nil on the fs/mem builds. History/purge
	// commands bind the narrow sub-interface they need and print an "unsupported
	// backend" message when it is nil, instead of type-asserting the store.
	Versions  store.VersionService
	Meta      *metamodel.Metamodel
	Paths     *project.Context
	Tracer    tracer.Tracer
	Searcher  search.Searcher
	Config    config.Loader
	Templater templating.Templater
	FS        storage.FS
	// World is the world `list` reads in when the user names none, from
	// the compiled worlds' default-world seam.
	World store.WorldScope
	// Families selects one row per entity whichever face it stores, for
	// per-type counts (worlds.Compiled.Families). Never a read world.
	Families store.WorldScope
	// Records is the raw record store, for `rela export --all`.
	//
	// Nil: accepted; the export then has no record rows to write.
	Records recordReader
	// Changesets is the raw proposal store, for `rela export --all`.
	//
	// Nil: accepted; the export then has no changesets to write.
	Changesets changesetReader
	// RecordRollups computes roll-ups over record types (TKT-VMSWSWP)
	// through the gated record service.
	//
	// Nil: accepted; such a roll-up is then left out.
	RecordRollups visibility.RecordAggregator
}

// writeServices is the read-write capability bundle. It embeds
// readServices (a write command almost always reads too), mirroring
// lua.WriteDeps embedding lua.ReadDeps.
//
// Audit is here for the version-purge commands (TKT-BW6UUL): purge is a
// store-level destructive op with no entity write, so it does NOT route
// through entitymanager.Manager (the write-path audit hook) — it emits
// the OpPurgeVersion record directly through the same sink the Manager
// writes to.
type writeServices struct {
	readServices
	EntityManager entityWriter

	// Recreator brings a deleted face back at its own id on `rela restore`,
	// create-only: it never falls through to a whole-record update when the
	// face was recreated in the meantime.
	Recreator entityRecreator
	Validator validator.Validator
	Audit     audit.Audit
	// AuditLog is the database audit log for `rela audit`. Nil on the fs
	// and memory tiers.
	AuditLog     auditLog
	LuaCache     *lua.Cache
	LuaWriteDeps lua.WriteDeps
	State        state.KV
	// MigState is the per-store migration record. Distinct from State: that
	// is node-local cache, this describes what the CONTENT conforms to.
	MigState datamigration.StateStore
	// VersionTags writes version tags through the entitymanager
	// (TKT-VO6VG9). Nil when no Services was assembled.
	VersionTags versionTagWriter
	// Comments is the commentary service as the migration commands use it:
	// they move and drop its threads alongside the rows they relocate
	// (BUG-6OZBP9). Nil: accepted — the project has commenting disabled.
	Comments datamigration.CommentThreads
	// Tokens manages connector tokens (TKT-01KZSO). Nil when the project
	// has no token store; TokensErr then says why.
	Tokens    tokenAdmin
	TokensErr error
	// IDPRoles erases stored IdP roles (GH-2118). Nil: accepted, the
	// build has no role store.
	IDPRoles idpRoleForgetter
	// Proposals follows and erases the content that proposals copied
	// (TKT-K5NDTA8). Nil: accepted, the build has no proposal store.
	Proposals proposalKeeper
}

// tokenAdmin returns the token manager, or the reason the project has none.
func (w *writeServices) tokenAdmin() (tokenAdmin, error) {
	if w.Tokens == nil {
		if w.TokensErr != nil {
			return nil, w.TokensErr
		}
		return nil, tokenstore.ErrNotConfigured
	}
	return w.Tokens, nil
}

// entityWriter is the write surface the CLI's mutating subcommands call. See
// the internal/entitymanager package doc for why each consumer declares its own
// interface rather than sharing one (TKT-IVSJV6).
//
// Eight of the manager's nine write methods. ValidateCreate is absent because
// no subcommand dry-runs a create — the CLI either writes or it doesn't, and
// the advisory path exists for the data-entry form.
type entityWriter interface {
	CreateEntity(ctx context.Context, e *entity.Entity, opts entity.CreateOptions) (*entity.CreateResult, error)
	UpdateEntity(ctx context.Context, e *entity.Entity) (*entity.UpdateResult, error)
	PatchEntity(ctx context.Context, id string, p entity.Patch) (*entity.UpdateResult, error)
	DeleteEntity(ctx context.Context, id string, cascade bool) (*entity.DeleteResult, error)
	DeleteEntityFace(ctx context.Context, id string, face entity.Face, cascade bool) (*entity.DeleteResult, error)
	RenameEntity(
		ctx context.Context, oldID, newID string, opts entity.RenameOptions,
	) (*entity.RenameResult, error)
	CreateRelation(
		ctx context.Context, key entity.RelationKey, opts entity.RelationOptions,
	) (*entity.Relation, error)
	UpdateRelation(
		ctx context.Context, key entity.RelationKey, opts entity.RelationOptions,
	) (*entity.Relation, error)
	DeleteRelation(ctx context.Context, key entity.RelationKey) error
}

// cliBundles is everything the kong wiring binds for command Run methods:
// the two capability bundles plus the focused services the CLI owns
// directly (attachment / renametype / analysis). Commands never see this
// type — each Run binds only the pieces it uses.
type cliBundles struct {
	read       *readServices
	write      *writeServices
	attachment *attachment.Service
	renametype *renametype.Service
	analysis   *analysis.Service
	leases     *leaseServices
	records    *recordServices
	channels   *channelServices
	flows      *flowServices
	reconcile  *reconcileServices
}

// newReadServices builds the read-only collaborators every CLI command
// shares.
func newReadServices(svc *appbuild.Services) readServices {
	read := readServices{
		Store:     svc.Store(),
		Versions:  svc.Versions(),
		Meta:      svc.Meta(),
		Paths:     svc.Paths(),
		Tracer:    svc.Tracer(),
		Searcher:  svc.Searcher(),
		Config:    svc.Config(),
		Templater: svc.Templater(),
		FS:        svc.FS(),
		World:     appbuild.CompiledWorlds(svc).DefaultWorld(),
		Families:  appbuild.CompiledWorlds(svc).Families(),
	}
	// Assigned only when present, so a missing store stays a nil interface.
	if rs := appbuild.RecordStore(svc); rs != nil {
		read.Records = rs
	}
	if ps := appbuild.ProposalStore(svc); ps != nil {
		read.Changesets = ps
	}
	read.RecordRollups = appbuild.RecordRollups(svc)
	return read
}

// setErasers sets what write needs to erase content outside the graph. Each is set
// only when svc has it: a nil pointer in the interface would pass a nil check.
func setErasers(write *writeServices, svc *appbuild.Services) {
	if r := appbuild.IDPRoles(svc); r != nil {
		write.IDPRoles = r
	}
	if k := appbuild.ProposalUpkeep(svc); k != nil {
		write.Proposals = k
	}
}

// newCLIBundles wires the focused services around an already-constructed
// appbuild.Services. Used by the kong wiring in production and by CLI
// test fixtures.
func newCLIBundles(svc *appbuild.Services) (*cliBundles, error) {
	owner, err := entitymanager.AttachmentsOf(svc.EntityManager())
	if err != nil { // coverage-ignore: defensive: appbuild always wires the manager's attachment lock
		return nil, fmt.Errorf("attachment service: %w", err)
	}
	att, err := attachment.New(attachment.Deps{
		Store:         svc.Store(),
		Meta:          svc.Meta(),
		EntityManager: owner,
		Locker:        owner,
		Authorizer:    attachment.AllowAllWrites{}, // operator shell: no ACL
		// Native MIME allowlist on the CLI attach path too (runner nil →
		// no external scan/transform until the cmd: harness is wired).
		Processor: attachment.NewPolicyProcessor(svc.Meta(), nil),
	})
	if err != nil { // coverage-ignore: defensive: attachment.New only fails on nil deps; newCLIBundles always passes a
		// valid appbuild.Services
		return nil, fmt.Errorf("attachment service: %w", err)
	}
	rt, err := renametype.New(renametype.Deps{
		FS:    svc.FS(),
		Meta:  svc.Meta(),
		Paths: svc.Paths(),
	})
	if err != nil { // coverage-ignore: defensive: renametype.New only fails on nil deps; newCLIBundles always passes a
		// valid appbuild.Services
		return nil, fmt.Errorf("renametype service: %w", err)
	}
	rows, err := appbuild.ServicesEntityRowPicker(svc)
	if err != nil {
		return nil, fmt.Errorf("analysis service: %w", err)
	}
	an, err := analysis.New(analysis.Deps{
		Store:       svc.Store(),
		Meta:        svc.Meta(),
		Tracer:      svc.Tracer(),
		LuaReadDeps: svc.LuaReadDeps(),
		LuaCache:    svc.ScriptEngine().LuaCache(),
		FS:          svc.FS(),
		Paths:       svc.Paths(),
		EntityRows:  rows,
	})
	if err != nil { // coverage-ignore: defensive: analysis.New only fails on nil deps; newCLIBundles always passes a
		// valid appbuild.Services
		return nil, fmt.Errorf("analysis service: %w", err)
	}
	read := newReadServices(svc)
	write := writeServices{
		readServices:  read,
		EntityManager: svc.EntityManager(),
		// `rela restore` is the operator shell, so it may bring back an
		// external ref (TKT-SM20FG).
		Recreator:    entitymanager.Recreator{M: svc.EntityManager(), WriteExternalRefs: true},
		Validator:    svc.Validator(),
		Audit:        svc.Audit(),
		AuditLog:     auditLogOf(svc),
		LuaCache:     svc.ScriptEngine().LuaCache(),
		LuaWriteDeps: svc.LuaWriteDeps(),
		State:        svc.State(),
		MigState:     svc.MigState(),
	}
	if tags := appbuild.VersionTags(svc); tags != nil {
		write.VersionTags = tags
	}
	// Assigned only when present: a nil *comments.Service stored in the
	// interface would pass the engine's nil check and panic on first use.
	if c := svc.Comments(); c != nil {
		write.Comments = c
	}
	if broker, err := appbuild.Tokens(svc); err != nil {
		write.TokensErr = err
	} else {
		write.Tokens = broker
	}
	setErasers(&write, svc)
	leases := &leaseServices{}
	// Assigned only when present, for the same reason as Comments above.
	if l := appbuild.Leases(svc); l != nil {
		leases.Svc = l
	}
	recs := &recordServices{}
	// Assigned only when present, for the same reason as Comments above.
	if rs := appbuild.Records(svc); rs != nil {
		recs.Svc = rs
	}
	channels, chErr := newChannelServices(svc)
	if chErr != nil { // coverage-ignore: newChannelServices only fails on a nil channel service
		return nil, chErr
	}
	flows := &flowServices{}
	// Assigned only when present, for the same reason as Comments above.
	if c := appbuild.FlowControlFor(svc); c != nil {
		flows.Ctl = c
	}
	// Built on first use: only `rela reconcile` reads element ranges.
	recon := &reconcileServices{Meta: svc.Meta(), Local: func() (reconclient.Local, error) {
		el, err := appbuild.Elements(svc)
		if err != nil {
			return nil, err
		}
		return visibleLocal{x: el}, nil
	}, Secret: func(name string) (string, error) {
		return globalSecret(svc.Paths().CacheDir, name)
	}}
	return &cliBundles{
		flows:      flows,
		reconcile:  recon,
		leases:     leases,
		records:    recs,
		channels:   channels,
		read:       &read,
		write:      &write,
		attachment: att,
		renametype: rt,
		analysis:   an,
	}, nil
}

// newChannelServices wires the channel commands to the project's channel
// service. It leaves every field empty when the project has no channels.
func newChannelServices(svc *appbuild.Services) (*channelServices, error) {
	channels := &channelServices{}
	// Assigned only when present: a nil service stored in the interface
	// would pass a nil check and panic on first use.
	if c := appbuild.ChannelService(svc); c != nil {
		channels.Svc = c
		files, err := realtime.NewFileOpener(c)
		if err != nil { // coverage-ignore: c is not nil
			return nil, err
		}
		channels.Files = files
		channels.Follow = func(ctx context.Context) <-chan struct{} { return appbuild.FollowChannels(ctx, svc) }
	}
	return channels, nil
}

// visibleLocal adapts the gated element reader to the local side of a
// reconcile run.
type visibleLocal struct{ x *visibility.Elements }

func (v visibleLocal) Sum(ctx context.Context, types reconclient.Types, r store.ElementRange) (reconclient.Sum, error) {
	rg, err := v.x.Fingerprint(ctx, visibility.ElementTypes(types), r)
	if err != nil {
		return reconclient.Sum{}, localRefusal(err)
	}
	return reconclient.Sum{Count: rg.Count, Fingerprint: rg.Sum.String()}, nil
}

func (v visibleLocal) List(
	ctx context.Context, types reconclient.Types, r store.ElementRange, limit int,
) (reconclient.Page, error) {
	page, err := v.x.List(ctx, visibility.ElementTypes(types), r, limit)
	if err != nil {
		return reconclient.Page{}, localRefusal(err)
	}
	rows := make([]reconclient.Row, len(page.Elements))
	for i, e := range page.Elements {
		rows[i] = reconclient.Row{Address: e.Address, Hash: e.Hash}
	}
	return reconclient.Page{Rows: rows, Last: page.Last, More: page.More}, nil
}

// localRefusal marks the element reader's refusals with the reconcile
// client's own, so the run splits or skips the range.
func localRefusal(err error) error {
	switch {
	case errors.Is(err, visibility.ErrRangeTooLarge):
		return fmt.Errorf("%w: %w", reconclient.ErrRangeTooLarge, err)
	case errors.Is(err, visibility.ErrRelationMetaGated):
		return fmt.Errorf("%w: %w", reconclient.ErrRelationMetaGated, err)
	}
	return err
}
