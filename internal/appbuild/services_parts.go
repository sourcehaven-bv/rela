package appbuild

import (
	"io"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/audit/sqlaudit"
	"github.com/Sourcehaven-BV/rela/internal/caldavalias"
	"github.com/Sourcehaven-BV/rela/internal/comments"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/piles"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/state"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/templating"
	"github.com/Sourcehaven-BV/rela/internal/userstate"
)

// projectIO is the project directory as [Services] sees it: where it is, the
// operator files read from it, and the runtime state kept beside it.
type projectIO struct {
	fs        storage.FS
	paths     *project.Context
	cfgLoader config.Loader
	templater templating.Templater
	stateKV   state.KV
}

// FS returns the filesystem that runtime state is written through. It is
// the project filesystem on most builds; [NewInMemory] sets it to a MemFS
// while operator config is still read from disk.
func (p *projectIO) FS() storage.FS { return p.fs }

// Paths returns the project context (root, metamodel path, etc.).
func (p *projectIO) Paths() *project.Context { return p.paths }

// Config returns the project's data-entry config loader.
func (p *projectIO) Config() config.Loader { return p.cfgLoader }

// Templater returns the entity/relation template service.
func (p *projectIO) Templater() templating.Templater { return p.templater }

// State returns the .rela cache-directory KV (or a sentinel error-KV
// when no cache dir is available).
func (p *projectIO) State() state.KV { return p.stateKV }

// accessPolicy is the authorization the assembly was built with: the gate
// every write passes, and the parsed policy and evaluator it came from.
type accessPolicy struct {
	acl acl.ACL
	// aclDeclarative is set when buildACL constructs a Declarative; nil
	// for NopACL, ReadOnlyACL, or when Declarative construction fails.
	aclDeclarative *acl.Declarative
	aclPolicy      *acl.Policy
	// fieldReads applies field-level `visible:` policy to the unattended
	// and identity-bearing read paths (TKT-425426). Never nil after
	// construction: [visibility.NopRedactor] when no policy declares
	// affordance grants, so the no-policy path stays byte-identical.
	//
	// It has no accessor on purpose. The underlying resolver must be fully
	// built before it is shared: [affordances.PolicyResolver.WithMachines]
	// is the one mutator on an otherwise-immutable value and is safe only
	// during single-threaded wiring. Constructing it once preserves that.
	fieldReads fieldReadPolicy
}

// ACL returns the authorization gate wired into entitymanager. Exposed
// so entry points (rela-server) can render operator warnings based on
// the active policy — e.g. "non-loopback bind without an acl.yaml" —
// without re-reading the file. The returned value is the exact ACL
// the Manager consults.
func (p *accessPolicy) ACL() acl.ACL { return p.acl }

// ACLPolicy returns the *acl.Policy parsed from acl.yaml, or nil when
// no policy file was present or the ACL was injected via [WithACL].
// Exposed so the data-entry server can build the policy-backed
// affordance resolver from the same policy the Manager authorizes
// against, without re-reading the file.
func (p *accessPolicy) ACLPolicy() *acl.Policy { return p.aclPolicy }

// ACLDeclarative returns the concrete *acl.Declarative when the wired
// ACL is one (the default when acl.yaml is present and parses); nil
// when ACL is NopACL or a test injected something else via [WithACL].
//
// Exposed so the affordance resolver can be built with the same
// Declarative the Manager uses — keeping the group expansion,
// containment, and Source attribution consistent across write authz
// and affordance verdicts. The field is set at construction time
// alongside `acl`; no runtime type assertion at the accessor.
func (p *accessPolicy) ACLDeclarative() *acl.Declarative { return p.aclDeclarative }

// auditTrail is where the assembly records writes and denials.
type auditTrail struct {
	audit audit.Audit
	// sqlAudit is the audit sink over the store's database, which replaces
	// Config.Audit on the database tiers. Shared along a reassembly chain and
	// closed by [Services.Close]. Nil on the fs and memory tiers.
	sqlAudit *sqlaudit.Sink
}

// Audit returns the audit sink wired into entitymanager. Exposed so
// httpapi handlers can emit `denied-write` rows for short-circuit
// rejections (affordance gates) that never reach the manager.
func (t *auditTrail) Audit() audit.Audit { return t.audit }

// AuditLog returns the database audit log, for `rela audit`.
//
// Nil: returned on the fs and memory tiers, which keep JSONL files.
func (t *auditTrail) AuditLog() *sqlaudit.Log {
	if t.sqlAudit == nil {
		return nil
	}
	return t.sqlAudit.Log()
}

// searchBackend is the search index of the store, and its gated view.
type searchBackend struct {
	searcher search.Searcher
	// visibleSearcher is the ACL-scoped search seam (TKT-BA8BSX):
	// the generic search.NewVisible wrapper on the fs/memory builds,
	// the pgstore-native implementation on the postgres build.
	visibleSearcher search.VisibleSearcher
	// searchCloser closes the search backend, and on the database tiers the
	// database with it. [Services.Close] runs it once.
	searchCloser io.Closer
}

// Searcher returns the search service (a sentinel error-searcher when
// the search backend failed to construct).
func (b *searchBackend) Searcher() search.Searcher { return b.searcher }

// VisibleSearcher returns the ACL-scoped search seam. Per-backend: the
// generic scope-filter wrapper on the fs/memory builds, the native
// SQL-composed implementation on the postgres build.
func (b *searchBackend) VisibleSearcher() search.VisibleSearcher { return b.visibleSearcher }

// userData is what people keep about entities outside the graph: snoozed
// suggestions, comments, piles, and the names their CalDAV clients gave.
type userData struct {
	userState userstate.Store
	// comments is the commentary layer (internal/comments). Nil when the
	// metamodel declares no `comments:` block — the feature then does not
	// exist, and the data-entry app serves no comment routes.
	comments      *comments.Service
	caldavAliases *caldavalias.Service
	// piles is the per-user piles service, built per assembly so its owner
	// check follows the current ACL.
	//
	// Nil: never, once assembled; every build has a backend.
	piles *piles.Service
	// pileStore is the backend under piles, which a re-assembly shares (see
	// [SharedBase.ForReassembly]).
	pileStore piles.Store
}

// UserState returns the next-action per-user state backend (snooze / mute /
// cooldown).
//
// Build-agnostic today: every build gets the in-memory backend, because this
// state is disposable — losing it costs a user one repeated suggestion, not
// data. When a durable backend lands it becomes a per-recipe choice like the
// store, and only the recipes change; this accessor and its consumers do not.
func (u *userData) UserState() userstate.Store { return u.userState }

// CalDAVAliases is the CalDAV<->rela resource alias service. Never nil: the
// service is always constructed (an empty table is the normal first-run state),
// so consumers need no nil check.
func (u *userData) CalDAVAliases() *caldavalias.Service { return u.caldavAliases }

// Comments returns the commentary service, or nil when the metamodel declares
// no enabled `comments:` block.
//
// Nil means the feature does not exist for this project: the data-entry app
// serves no comment routes and no storage is created. Callers must nil-check
// rather than assume a usable service.
func (u *userData) Comments() *comments.Service { return u.comments }

// Piles returns the per-user piles service.
//
// Nil: never returned on an assembled Services; every build has a backend.
func (u *userData) Piles() *piles.Service { return u.piles }
