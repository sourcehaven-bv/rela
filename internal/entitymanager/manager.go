package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/autocascade"
	"github.com/Sourcehaven-BV/rela/internal/computed"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/templating"
	"github.com/Sourcehaven-BV/rela/internal/writerule"
)

// TemplateLoader is the narrow consumer-side surface entitymanager
// needs from a templating implementation. The full
// [templating.Templater] interface has five methods; Manager calls
// exactly two. Defining this interface here (AGENTS.md
// "consumer-side interfaces" rule) lets tests stub two methods
// instead of five, and keeps Manager decoupled from the
// template-generation half of templating's API.
type TemplateLoader interface {
	EntityTemplate(ctx context.Context, entityType, variant string) (*templating.Template, error)
	RelationTemplate(ctx context.Context, relationType string) (*templating.Template, error)
}

// Manager is the production entity-manager implementation — the whole of this
// package's write API. It runs metamodel validation, automation rules (via
// [triggers.Engine]), and dispatches automation cascades through an
// [autocascade.Runner].
//
// Manager is constructed at each per-command wiring site (cmd/rela,
// cmd/rela-server, cmd/rela-desktop, plus subcommands that need their own
// write path). Consumers depend on a scoped consumer-side interface declared
// in their OWN package, never on a wide one declared here (see AGENTS.md and
// the package doc): appbuild hands out *Manager, and each consumer's
// interface is satisfied structurally. The wide package-level EntityManager
// interface that used to sit beside this type was removed in TKT-IVSJV6.
//
// Pipeline shapes preserved from the pre-decomposition workspace
// implementation (see PLAN-HQ5Y):
//
//   - Create: createCore (validate → write) → triggers.Process →
//     apply property changes → re-write if changed → cascade.
//     Engine.Process runs here (not inside Runner) because
//     the property writes must land on the entity and be persisted before
//     cascade dispatches.
//   - Update: validate → engine.Process(if oldEntity != nil) →
//     apply property changes → write → cascade.
//   - Delete: lookup → collect incident relations → delete relations
//     → delete entity. No automation, no cascade.
//   - Rename: validate → write at new ID → rewrite incident relations
//     → delete old. No automation, no cascade, no re-validation.
//   - CreateRelation: fetch endpoints → validate type → check duplicate
//     → apply template → write → relation_created triggers.
//   - UpdateRelation: fetch existing → merge properties → MetaUnset →
//     content → write. No automation.
//   - DeleteRelation: delete → relation_removed triggers.
type Manager struct {
	deps Deps

	// bypassACL marks this Manager as an ELEVATED write handle: its writes
	// skip the ACL deny (TKT-D8T148, the `rela.bypass_acl(...)` path). It is
	// false on the normal Manager and set true ONLY on the throwaway handle
	// returned by Manager.elevated. Carrying elevation on the object (not
	// the context) is what makes it leak-proof: a nested cascade an elevated
	// write triggers re-dispatches with the gated Manager (see the cascade
	// dispatch sites, which pass `m.gated()` as the Mutator), so elevation
	// never propagates to descendant writes.
	bypassACL bool

	// cascadeWrite marks a handle an automation cascade writes through
	// (cascadeHost). Its writes were authorized by the write that triggered
	// the cascade, so authorizeAndAudit neither consults the ACL nor records
	// a bypass: every cascadeHost write has always been ungated, and a bypass
	// row per cascade step would misreport an ordinary automation as an
	// elevated one. Set only by cascadeHost, on a throwaway handle.
	cascadeWrite bool

	// fieldGate marks a handle whose caller-authored property and edge
	// writes pass [Deps.FieldGate]. Set only by [FieldGated].
	fieldGate bool

	// planning marks the handle of [Changesets.Plan]: authorization asks what
	// the principal may propose. Only [planningHandle] sets it, on a store
	// that cannot write.
	planning bool
}

// elevated returns a throwaway Manager handle whose writes skip the ACL deny.
// Shares all deps with the receiver; differs only in bypassACL. Reserved for
// the script-runner's elevated write handle (rela.bypass_acl). NOT exported as
// a general capability — callers obtain it only through the autocascade
// Mutator seam for an allow_acl_bypass action.
func (m *Manager) elevated() *Manager {
	return &Manager{deps: m.deps, bypassACL: true}
}

// Elevated satisfies [autocascade.ElevatedProvider] (TKT-D8T148): it hands the
// script runner an elevated Mutator for an `allow_acl_bypass` action. Exported
// only to cross the package boundary to the script runner; the returned handle
// bypasses the ACL deny but preserves the real principal in audit and never
// propagates elevation into nested cascades (it dispatches via gated()).
func (m *Manager) Elevated() autocascade.Mutator {
	return m.elevated()
}

// gated returns a non-elevated Manager sharing the receiver's deps. On a normal
// Manager it returns the receiver; on an elevated or cascade-writer handle it
// strips the bypass. Used at cascade-dispatch sites so a nested cascade
// triggered by an elevated write runs with normal ACL authority — elevation
// does not propagate to descendants (the leak the ctx-marker approach would
// have had).
func (m *Manager) gated() *Manager {
	if !m.bypassACL && !m.cascadeWrite && !m.fieldGate {
		return m
	}
	return &Manager{deps: m.deps}
}

// FieldGated returns a handle on m's deps whose caller-authored property
// writes (TKT-0XL8MF) and edge adds and removals (TKT-ZNS7V8) pass
// [Deps.FieldGate], for surfaces with no check of their own: MCP on
// rela-server, scheduled Lua, CalDAV memberships. The default handle skips
// the gate, because its callers check themselves or act for the operator,
// except for the order key of a move or renumber, which every handle judges
// (BUG-T0MFVJG). Cascades dispatch through gated() and stay ungated
// (RR-00ERM9); an elevated handle skips the gate (RR-BA1NIV).
//
// Nil: rejected (panics); wiring hands it the manager it built.
func FieldGated(m *Manager) *Manager {
	return &Manager{deps: m.deps, fieldGate: true}
}

// fieldGated reports whether writes through m pass the [FieldWriteGate].
func fieldGated(m *Manager) bool {
	return m.fieldGate && !m.bypassACL && !m.cascadeWrite
}

// auditedDenial is a refusal that writes its own audit summary.
// affordances.FieldWriteError is one.
type auditedDenial interface {
	error
	AuditSummary() string
}

// checkFieldWrite asks the [FieldWriteGate] and records a refusal as a
// denied write, like a row-level refusal (deniedWriteRecord). Without the
// record, a caller probing read-only fields over MCP or Lua would leave no
// trace. A plain function: Manager is at its method cap.
func checkFieldWrite(ctx context.Context, m *Manager, e *entity.Entity, set map[string]any, unset []string) error {
	return recordFieldDenial(ctx, m, e, m.deps.FieldGate.CheckFieldWrite(ctx, e, set, unset))
}

// checkContentWrite asks the [FieldWriteGate] whether the caller may change
// the body of stored to content, and records a refusal like checkFieldWrite.
// It asks only when the body changes. A grant's write (recheck) asks on any
// handle, judged against the row this attempt read, so the caller's own
// earlier check cannot go stale between a retry's reads.
func checkContentWrite(ctx context.Context, m *Manager, stored *entity.Entity, content *string, recheck bool) error {
	if content == nil || *content == stored.Content {
		return nil
	}
	if !fieldGated(m) && (!recheck || m.bypassACL || m.cascadeWrite) {
		return nil
	}
	return recordFieldDenial(ctx, m, stored, m.deps.FieldGate.CheckContentWrite(ctx, stored))
}

// checkCreateFieldWrite is checkFieldWrite for a create of e: the gate judges
// the properties against what the caller may write when creating, not when
// updating (BUG-Y5UF3K).
func checkCreateFieldWrite(ctx context.Context, m *Manager, e *entity.Entity, set map[string]any) error {
	return recordFieldDenial(ctx, m, e, m.deps.FieldGate.CheckCreateFieldWrite(ctx, e, set))
}

// recordFieldDenial records a field-gate refusal of a write to e as a denied
// write and returns err unchanged.
//
// Nil: err accepted (nothing refused, nothing recorded).
func recordFieldDenial(ctx context.Context, m *Manager, e *entity.Entity, err error) error {
	if err == nil || isAffordanceProbe(ctx) {
		return err
	}
	summary := "denied: " + err.Error()
	var d auditedDenial
	if errors.As(err, &d) {
		summary = d.AuditSummary()
	}
	m.deps.Audit.Record(audit.Stamp(ctx, audit.Record{
		Time:        time.Now().UTC(),
		Op:          audit.OpDeniedWrite,
		Subject:     &audit.Subject{Kind: "entity", Type: e.Type, ID: e.ID},
		Principal:   principal.From(ctx),
		TriggeredBy: audit.TriggeredByFrom(ctx),
		AssertedBy:  audit.AssertedByFrom(ctx),
		Summary:     summary,
	}))
	return err
}

// Compile-time assertion: Manager must satisfy the autocascade.Mutator
// surface (the per-cascade write handle scripted actions receive), so a
// drift surfaces at this type rather than at the call site that passes
// Manager into Request.Mutator.
//
// There is deliberately no assertion against a package-local write
// interface: the wide EntityManager one was deleted in TKT-IVSJV6, and its
// replacements are declared at each CONSUMER (lua.Mutator,
// attachment.Stamper, mcp.EntityWriter, and the unexported ones in
// internal/cli and internal/httpapi). Asserting against them here would
// re-import every consumer and reinstate the coupling the split removed;
// each is checked where it is used, at its own wiring site.
var _ autocascade.Mutator = (*Manager)(nil)

// Deps is the constructor input for [New]. Using a struct keeps the
// constructor signature stable as new collaborators land (audit,
// principal, policy in subsequent tickets).
type Deps struct {
	// Store is the authoritative persistence layer. Required.
	Store store.Store

	// Meta is the active metamodel. Manager uses it for
	// ValidateEntity (entity writes) and ValidateRelation (relation
	// writes). Required.
	Meta *metamodel.Metamodel

	// Templater applies entity-creation and relation-creation
	// templates. The full [templating.Templater] satisfies this
	// narrow contract structurally. Required (use a no-op in tests).
	Templater TemplateLoader

	// Automation runs the project's triggers; see [AutomationDeps].
	Automation AutomationDeps

	// Audit receives one record per successful entity / relation write.
	// Required. Production wiring passes a [audit.Filesystem]; tests use
	// [audit.NewMemory] or [audit.Nop]. Never substitute a silent nil —
	// the constructor rejects nil so missing audit fails fast at wiring
	// time, not later as silently-dropped forensic data.
	Audit audit.Audit

	// ACL gates every write entry point. Required. Production wiring
	// passes [acl.NopACL] (no acl.yaml) or [acl.Declarative] (acl.yaml
	// present); `rela-server --read-only` injects [acl.ReadOnlyACL].
	// Tests use [acl.NopACL] unless they assert on the deny path.
	// Never substitute a silent nil — the constructor rejects nil so
	// missing ACL fails fast at wiring time, not later as a silently
	// disabled authz gate.
	ACL acl.ACL

	// Observers are told of stored writes; see [WriteObservers].
	Observers WriteObservers

	// Transitions enforces enum state machines on the write path (TKT-E4LW2):
	// transition legality, guard permissions, and preconditions. Required so
	// no write path can silently skip the machine — but a metamodel with no
	// transitions compiles to an empty enforcer whose checks are no-ops, so
	// "required" costs nothing when the feature is unused. Constructed once at
	// startup by [transitions.CompileTransitions] and injected; the Manager never
	// re-derives it from the metamodel.
	Transitions TransitionEnforcer

	// Computed is the compiled materialized-property evaluator. If omitted,
	// New compiles it from Meta so a wiring omission can never skip
	// computation. Production appbuild injects the already-compiled set.
	Computed *computed.Set

	// TransitionChecks answers what Transitions asks about the principal and
	// the graph; see [TransitionChecks].
	TransitionChecks TransitionChecks

	// FieldGate decides whether the ctx principal may author the specific
	// property changes in a [Manager.PatchEntity] call. Required — pass
	// [AllowAllFieldGate] to opt out explicitly.
	//
	// It is a CAPABILITY injected at the wiring site, never inferred from
	// identity (the write-side analog of the read-side AllowAllReader,
	// DEC-ZBI39P). Operator-trust-boundary entry points (CLI) wire
	// AllowAllFieldGate because they have full access by design;
	// request-scoped surfaces get the policy-backed implementation
	// (TKT-0XL8MF); see [FieldWriteGate].
	//
	// Required rather than optional-nil on purpose: a silently-nil authz
	// gate is the "forgotten wiring must not become an ACL bypass" failure
	// (RR-X9NVHI), and it matches how ACL and Audit are already handled.
	FieldGate FieldWriteGate

	// Copies gates the copy engine; see [CopyDeps].
	Copies CopyDeps

	// AttachmentLocker serializes changes to one (entity, file property)
	// between the attachment service, the copy engine and DeleteEntityFace;
	// see [AttachmentLocker].
	//
	// Nil: accepted only when the metamodel declares no `file` property,
	// because then there are no references to count. Rejected otherwise:
	// without the lock a copy racing a delete could leave a reference to
	// deleted bytes.
	AttachmentLocker AttachmentLocker

	// AnchorGuard applies the realtime channels' `on_entity_delete` rules
	// before a delete or rename writes (see [AnchorGuard]). Required: pass
	// [NopAnchorGuard] to opt out explicitly, as a build or test without
	// channels does.
	AnchorGuard AnchorGuard

	// TxHooks are told of writes inside their store transaction.
	TxHooks TxHooks

	// ValidationMode is the deployment's validation policy (DEC-OYV2AK).
	// The zero value is [ValidationAdvisory].
	ValidationMode ValidationMode

	// Clock is the clock behind `{{now}}` and `{{today}}` in copy and
	// conversion templates, computed properties compiled here when Computed
	// is nil, sequence numbers, and today() in `enforce: write` rules. Audit and version
	// stamps do not read it: they record when a write really happened.
	//
	// Nil: accepted — the wall clock.
	Clock func() time.Time

	// ReservedIDs holds the generated ids of open proposals, which a create
	// skips. Without it a live create takes the id of the oldest proposal,
	// and that proposal can never be accepted.
	//
	// Nil: accepted — no proposals.
	ReservedIDs ReservedIDs

	// writeRules is the compiled `enforce: write` validation rules of Meta.
	// [New] compiles it, so no wiring site can forget it.
	writeRules *writerule.Set

	// scopes is the compiled `within:` relations of Meta (TKT-5GK80Q9).
	// [New] compiles it. Nil: accepted — the schema declares none.
	scopes *scopeIndex
}

// AutomationDeps runs the project's triggers and the cascade they start.
type AutomationDeps struct {
	// Engine is the rule-evaluation engine. Manager calls it
	// on EventEntityCreated / EventEntityUpdated to discover side
	// effects. Optional: nil disables automation processing.
	Engine *triggers.Engine

	// Cascade is the autocascade Runner that orchestrates automation
	// side effects after a write. Required iff Engine is non-nil.
	Cascade *autocascade.Runner

	// Scripts executes scripted automation actions during a
	// cascade. May be nil if no scripted automations are configured;
	// Runner records each scripted action as a per-action error when
	// no Scripts is supplied. Wiring sites that need
	// transport-specific deps (e.g. Lua) construct one with the
	// static read deps at this layer; the per-cascade mutator is
	// supplied by Manager via [autocascade.Request.Mutator] (see
	// internal/script/luascriptrunner.go for the Lua adapter).
	Scripts autocascade.ScriptRunner
}

// WriteObservers are told of a write after it is stored. All are optional. A
// failed notification is logged and does not fail the write, which already
// happened. Hooks that must run inside the transaction are [TxHooks].
//
// RelationVersions may also be a [RelationLineageReader]. That one is read
// before the write. A failed read stops a relation write or a conversion, but
// not the delete of an entity.
type WriteObservers struct {
	// Versions captures a synchronous entity version for rename and
	// delete (see [VersionRecorder]). Optional: nil disables synchronous
	// version capture (fs/mem builds, and the postgres build's create/update
	// versions are handled by the store's periodic sweep, not this hook).
	Versions VersionRecorder

	// Aliases is notified when an entity is renamed or deleted so a
	// subsystem holding references BY ENTITY ID (the CalDAV alias service) can
	// rewrite them (see [AliasRewriter]). Optional: nil disables the hook.
	Aliases AliasRewriter

	// RelationVersions captures a synchronous relation version for
	// relation delete (explicit and entity-cascade) and endpoint rename (see
	// [RelationVersionRecorder]). Optional: nil disables it (fs/mem builds; the
	// postgres build's relation create/update versions come from the sweep).
	RelationVersions RelationVersionRecorder
}

// TransitionChecks answers the questions a state-machine transition asks
// beyond the transition table.
type TransitionChecks struct {
	// Guard answers the guard question for a state-machine
	// transition (does the ctx principal hold permission P for the subject).
	// May be nil: a nil guard makes every guarded edge fail closed, which is
	// the safe default when no ACL-backed guard was wired. Production wiring
	// supplies an adapter over the ACL; the direct-CLI/no-policy case is
	// handled inside that adapter (it allows when there is no policy).
	Guard transitions.PermissionGuard

	// Graph answers has_relation/count_relations for a transition
	// `when:` precondition. May be nil when no precondition needs the graph;
	// a `when:` that queries the graph then evaluates against an empty graph.
	Graph transitions.GraphLookup
}

// CopyDeps gates the reads and the permission of a copy.
type CopyDeps struct {
	// Visibility is the CALLER'S read gate, used only by CROSS-ENTITY
	// copies (TKT-C1XUA8, design doc §9.2).
	//
	// Deliberately NOT used by same-entity copies: those run elevated,
	// because hidden fields travel with the entity and the same policy
	// governs them on the target face. Routing them through this gate would
	// be the redacted-read-feeds-a-write bug, which destroys the fields the
	// principal could not see.
	//
	// Nil: accepted without a policy — the read is then raw, which is what
	// every other read on such a deployment does, and is what the CLI passes.
	// REJECTED when ACL is an [*acl.Declarative]; pass
	// [AllowAllCopyVisibility] to opt out explicitly. See [requireCopyGates]
	// for why the tolerance is conditioned rather than unconditional.
	Visibility CopyReader

	// Guard evaluates a copy definition's `guard:` permission against the
	// SOURCE entity, so "the owner of THIS doc may publish it" works without
	// a global grant. Nil makes a GUARDED copy fail closed, matching the
	// transition enforcer's nil-guard rule; an unguarded copy is unaffected.
	Guard CopyGuard

	// ReadGate answers "may this principal READ the copy's source at
	// all", before either half of the elevation split runs (TKT-C1XUA8).
	// Elevation decides which FIELDS travel, not whether the principal may
	// touch the entity.
	//
	// Nil: accepted without a policy — a deployment with no acl.yaml has no
	// gate to consult, and every other read on it is ungated too. REJECTED
	// when ACL is an [*acl.Declarative]; pass [AllowAllCopyReadGate] to opt
	// out explicitly. This used to say "required in spirit and nil-tolerant
	// in practice", which is exactly the gap [requireCopyGates] closes.
	ReadGate CopyReadGate
}

// FieldWriteGate answers whether the ctx principal may write the named
// properties of e. Defined here at the call site (AGENTS.md consumer-side
// interfaces) so entitymanager needs no dependency on the affordance
// resolver that backs it in production.
//
// It runs on PatchEntity and CreateEntity of a [FieldGated] handle, after
// the row-level decision (RR-32XA5V). UpdateEntity and RecreateEntity never
// run it: their callers check fields first or act for the operator.
// Production wires the policy-backed gate from internal/affordances, or
// [AllowAllFieldGate] for a deployment without field grants (TKT-0XL8MF).
//
// set holds the properties being upserted (key → new value); unset holds
// the ones being removed. An implementation returns a non-nil error to
// refuse the write; the error surfaces to the caller unwrapped, so it
// should carry whatever structured denial detail the surface needs.
//
// **Scope: caller-authored changes only.** Automation-derived properties
// ([triggers.Result.Writes]) are system writes and are
// deliberately NOT passed through this gate. The gate enforces parity with
// what the affordance resolver would surface to this principal on a read —
// and automation is the system acting, not the principal. Gating it would
// mean a user who cannot author `status` could never trigger an automation
// that sets `status`, breaking ordinary workflow automations (RR-00ERM9).
//
// The first two methods differ only in the operation they judge. A role
// without a `fields:` block grants every field it may write, and which verb
// that takes depends on the operation: update for CheckFieldWrite (a patch of
// an existing row), create for CheckCreateFieldWrite (BUG-Y5UF3K).
//
// CheckContentWrite judges a change to the body of the existing row e. The
// manager asks it only when a patch changes the body.
//
// CheckRelationMetaWrite judges the meta keys a relation create or update of
// a [FieldGated] handle names, against the relation `fields:` grants of the
// edge's source row (BUG-O8QP7GX). CheckRelationOp judges adding
// ([acl.OpCreate]) or removing ([acl.OpDelete]) an edge of relType against
// the `relations:` rules of source (TKT-ZNS7V8).
//
// HiddenFields names the fields of the stored row e that the caller cannot
// read: properties, and [acl.ContentField] for the body. A changeset review
// compares only the others.
//
// WriteRecheck returns the part of the CheckFieldWrite verdict on the row e
// that another writer can change, such as the flow runs on the row
// (TKT-XI7IDBS). The manager calls it before the write's store transaction
// and runs the returned check inside it, on a ctx that carries the
// transaction's view ([store.ContextWithTxView]). The check must not read
// through a second connection of the store's database: the store's write
// lock is held while it runs.
//
// Nil: returned when no part of the verdict can change under the caller.
type FieldWriteGate interface {
	CheckFieldWrite(ctx context.Context, e *entity.Entity, set map[string]any, unset []string) error
	WriteRecheck(ctx context.Context, e *entity.Entity, set map[string]any, unset []string) func(context.Context) error
	CheckCreateFieldWrite(ctx context.Context, e *entity.Entity, set map[string]any) error
	CheckContentWrite(ctx context.Context, e *entity.Entity) error
	CheckRelationMetaWrite(
		ctx context.Context, source acl.EdgeSource, relType string, set map[string]any, unset []string,
	) error
	CheckRelationOp(ctx context.Context, source acl.EdgeSource, relType string, op acl.Op) error
	HiddenFields(ctx context.Context, e *entity.Entity) map[string]struct{}
}

// AllowAllFieldGate permits every field write. It is the explicit opt-out
// for surfaces that sit on the operator trust boundary (the CLI, where the
// caller already has full filesystem access to the data) and for tests.
//
// Named and passed deliberately, exactly like [acl.NopACL] — never the
// result of leaving [Deps.FieldGate] nil.
type AllowAllFieldGate struct{}

// CheckFieldWrite implements [FieldWriteGate] by allowing everything.
func (AllowAllFieldGate) CheckFieldWrite(
	context.Context, *entity.Entity, map[string]any, []string,
) error {
	return nil
}

// WriteRecheck implements [FieldWriteGate]: an allow-all verdict reads
// nothing, so there is nothing to ask again.
func (AllowAllFieldGate) WriteRecheck(
	context.Context, *entity.Entity, map[string]any, []string,
) func(context.Context) error {
	return nil
}

// CheckCreateFieldWrite implements [FieldWriteGate] by allowing everything.
func (AllowAllFieldGate) CheckCreateFieldWrite(context.Context, *entity.Entity, map[string]any) error {
	return nil
}

// CheckContentWrite implements [FieldWriteGate] by allowing everything.
func (AllowAllFieldGate) CheckContentWrite(context.Context, *entity.Entity) error {
	return nil
}

// CheckRelationMetaWrite implements [FieldWriteGate] by allowing everything.
func (AllowAllFieldGate) CheckRelationMetaWrite(
	context.Context, acl.EdgeSource, string, map[string]any, []string,
) error {
	return nil
}

// CheckRelationOp implements [FieldWriteGate] by allowing everything.
func (AllowAllFieldGate) CheckRelationOp(context.Context, acl.EdgeSource, string, acl.Op) error {
	return nil
}

// TransitionEnforcer is the narrow contract the Manager needs from the
// compiled state machines: enforce an update (old→new) and a create's entry
// value. Defined at the call site (AGENTS.md consumer-side interfaces);
// [*transitions.Transitions] satisfies it.
// CopyReader is the caller-scoped read a CROSS-ENTITY copy sees. Narrow by
// design: the copy needs one lookup, and taking the whole visibility.Reader
// would bind this package to methods it never calls.
//
// Get returns (nil, false, nil) indistinguishably for denied, missing and
// type-mismatched — whether an entity exists is a genuine secret.
type CopyReader interface {
	// Get returns the entity's stored face as the ctx principal may see it:
	// row-gated, FACE-gated (a `type@face` grant that excludes face is a
	// miss), and field-redacted. Denied and absent are indistinguishable.
	//
	// Redaction must name every hidden field in [entity.Entity.Redacted],
	// whether or not it holds a value: a task-item conversion refuses on
	// that list, and answering only for stored values would tell the caller
	// which hidden fields are empty. visibility.Redact does this.
	Get(ctx context.Context, entityType, id string, face entity.Face) (*entity.Entity, bool, error)
}

// CopyGuard answers a copy definition's `guard:` permission for one subject.
//
// The same shape as transitions.PermissionGuard, and satisfied by the same wiring —
// the point of reusing the vocabulary is that the two cannot drift into
// asking different questions. Subject is the bare entity id, matching the
// conferral model: identity-scoped roles confer on the entity in every
// world, and the face-granularity already lives in the write grant.
// CopyReadGate is the row-level read verdict for a copy's SOURCE. Narrow by
// design; satisfied by the same acl.Request the rest of the read path uses.
type CopyReadGate interface {
	// PermitsReadFace is the row verdict for the id AND the face allowlist
	// for the stored face being read. Face-blind gating here would let a
	// principal granted `read: [page@published]` promote a draft it may not
	// read; [acl.Request.PermitsReadFace] is the production implementation.
	PermitsReadFace(ctx context.Context, entityType, entityID string, face entity.Face) (bool, error)
}

// AllowAllCopyReadGate permits reading every copy source. It is the explicit
// opt-out from [requireCopyGates] for a surface that sits on the operator
// trust boundary, and for tests that build a policy-backed [Deps] without
// caring about the copy path.
//
// Named and passed deliberately, exactly like [AllowAllFieldGate] and
// [acl.NopACL] — never the result of leaving [CopyDeps.ReadGate] nil, because
// that is the shape a forgotten wiring takes.
type AllowAllCopyReadGate struct{}

// PermitsReadFace implements [CopyReadGate] by permitting everything.
func (AllowAllCopyReadGate) PermitsReadFace(
	context.Context, string, string, entity.Face,
) (bool, error) {
	return true, nil
}

// AllowAllCopyVisibility reads a copy source raw — no row gate, no field
// redaction. The explicit opt-out counterpart to [AllowAllCopyReadGate];
// the same "named, never nil" rule applies.
//
// Unlike the other opt-outs it needs a store to read through, so the field is
// unexported and [NewAllowAllCopyVisibility] is the only way to build one. A
// bare `AllowAllCopyVisibility{}` would pass [requireCopyGates] and then nil-
// panic on the first cross-entity copy — the deferred-downstream-symptom
// failure this whole guard exists to prevent, reintroduced by its own opt-out.
type AllowAllCopyVisibility struct{ store store.Store }

// NewAllowAllCopyVisibility builds the ungated copy reader.
//
// Nil: st is rejected — a nil store here is broken under ANY ACL, not only a
// policy-backed one, which is why this is validated at construction rather
// than inside [requireCopyGates].
func NewAllowAllCopyVisibility(st store.Store) (AllowAllCopyVisibility, error) {
	if st == nil {
		return AllowAllCopyVisibility{}, errors.New(
			"entitymanager: NewAllowAllCopyVisibility: Store is required")
	}
	return AllowAllCopyVisibility{store: st}, nil
}

// Get implements [CopyReader] by reading the stored face ungated. entityType
// is ignored: allow-all draws no per-type distinction.
//
// A store error is reported as a MISS rather than propagated, matching
// appbuild's real copyVisibility so a caller's `!ok` handling is uniform
// across the two. Note the usual "absent and denied are indistinguishable"
// rationale does NOT apply here — this gate denies nothing, so there is no
// confidentiality property to preserve; the reason is shape-consistency
// alone. Both share the same wart: a transient store failure surfaces to the
// operator as ErrCopySourceMissing for an entity that plainly exists.
func (v AllowAllCopyVisibility) Get(
	ctx context.Context, _, id string, face entity.Face,
) (*entity.Entity, bool, error) {
	e, err := v.store.GetEntity(ctx, entity.Ref{ID: id, Face: face})
	if err != nil {
		return nil, false, nil //nolint:nilerr // a miss, to match copyVisibility's shape; see the doc comment
	}
	return e, true, nil
}

type CopyGuard interface {
	HoldsPermission(ctx context.Context, entityID, permission string) bool
}

type TransitionEnforcer interface {
	EnforceUpdate(
		ctx context.Context, old, updated *entity.Entity,
		guard transitions.PermissionGuard, lookup transitions.GraphLookup,
	) error
	EnforceCreate(ctx context.Context, e *entity.Entity) error
}

// New constructs a Manager and validates required collaborators.
func New(d Deps) (*Manager, error) {
	if d.Store == nil {
		return nil, errors.New("entitymanager: New: Store is required")
	}
	if d.Meta == nil {
		return nil, errors.New("entitymanager: New: Meta is required")
	}
	if d.Templater == nil {
		return nil, errors.New("entitymanager: New: Templater is required")
	}
	if d.Audit == nil {
		return nil, errors.New("entitymanager: New: Audit is required (use audit.Nop{} to opt out)")
	}
	if d.ACL == nil {
		return nil, errors.New("entitymanager: New: ACL is required (use acl.NopACL{} to opt out)")
	}
	if d.Transitions == nil {
		return nil, errors.New(
			"entitymanager: New: Transitions is required (use transitions.CompileTransitions; an empty set is a no-op)")
	}
	if d.Clock == nil {
		d.Clock = time.Now
	}
	if d.Computed == nil {
		compiled, err := computed.CompileWithClock(d.Meta, d.Clock)
		if err != nil {
			return nil, fmt.Errorf("entitymanager: New: %w", err)
		}
		d.Computed = compiled
	}
	rules, err := writerule.NewSet(d.Meta, writerule.WithClock(d.Clock))
	if err != nil {
		return nil, fmt.Errorf("entitymanager: New: %w", err)
	}
	d.writeRules = rules
	d.scopes = newScopeIndex(d.Meta)
	if d.FieldGate == nil {
		return nil, errors.New(
			"entitymanager: New: FieldGate is required (use entitymanager.AllowAllFieldGate{} to opt out)")
	}
	if d.AnchorGuard == nil {
		return nil, errors.New(
			"entitymanager: New: AnchorGuard is required (use entitymanager.NopAnchorGuard{} to opt out)")
	}
	if (d.Automation.Engine == nil) != (d.Automation.Cascade == nil) {
		return nil, errors.New(
			"entitymanager: New: Automation.Engine and Automation.Cascade must be supplied together (both non-nil or both nil)",
		)
	}
	if err := requireCopyGates(d); err != nil {
		return nil, err
	}
	if d.AttachmentLocker == nil && metamodel.HasFileProperties(d.Meta) {
		return nil, errors.New(
			"entitymanager: New: AttachmentLocker is required when the metamodel declares a file property")
	}
	return &Manager{deps: d}, nil
}

// requireCopyGates refuses a policy-backed deployment that forgot to wire the
// copy read gates.
//
// [CopyDeps.ReadGate] and [CopyDeps.Visibility] are nil-tolerant on purpose:
// a deployment with no acl.yaml has no gate to consult, and every other read
// on it is raw too. But that tolerance is only safe while nil actually MEANS
// "no policy". When a real policy is present and these two are nil, the copy
// path degrades silently: [copyEngine.authorizeCopy] skips its read check
// entirely and [copyEngine.readCopySource] takes the raw-store branch for
// cross-entity copies, so a principal can read a source entity — and the
// `visible:`-hidden fields on it — that every other read path would refuse.
// There is no error and no log line; the only marker was a code comment.
//
// So the nil-tolerance is conditioned rather than removed. The test for "a
// real policy" is that the ACL is an [*acl.Declarative]: that is the only
// implementation compiled from an operator's acl.yaml, and it is the identical
// test appbuild's buildEntityManager already applies to decide whether the
// gates it wires behave actively. [acl.NopACL] and [acl.ReadOnlyACL] are
// deliberately excluded — the former IS the no-policy case, and the latter
// denies every write without expressing any per-principal read policy for a
// gate to enforce.
//
// Checking d.ACL == nil instead would be vacuous: ACL is already required
// above, so it is never nil by the time this runs.
//
// The assertion is safe only because the implementation set is CLOSED — an
// unrecognized type falls through to "no policy", i.e. open, whereas
// internal/httpapi spells the same question as a switch that fails closed.
// A decorating implementation would split those two apart. That is guarded in
// the acl package itself by TestACLImplementations_AreAClosedSet, which fails
// on a new implementation and names the sites to update.
//
// This is the same fail-fast posture as [Deps.FieldGate] (RR-X9NVHI:
// forgotten wiring must not become an ACL bypass) and the sibling
// [CopyDeps.Guard], which already fails closed on a guarded copy. Those two
// made the copy READ gates the odd ones out; this closes that asymmetry at
// the load-time moment the rest of New already uses.
//
// Nil: rejected when ACL is *acl.Declarative — pass AllowAllCopyReadGate and
// AllowAllCopyVisibility to opt out explicitly.
func requireCopyGates(d Deps) error {
	if _, policyActive := d.ACL.(*acl.Declarative); !policyActive {
		return nil
	}
	var missing, optOuts []string
	if d.Copies.ReadGate == nil {
		missing = append(missing, "Copies.ReadGate")
		optOuts = append(optOuts, "AllowAllCopyReadGate{}")
	}
	if d.Copies.Visibility == nil {
		missing = append(missing, "Copies.Visibility")
		optOuts = append(optOuts, "NewAllowAllCopyVisibility(store)")
	}
	if len(missing) == 0 {
		return nil
	}
	// Name only what is actually missing, in both halves of the message: a
	// half-wired Deps that is told to re-wire the gate it already supplied
	// sends the operator looking at correct code.
	return fmt.Errorf(
		"entitymanager: New: %s required when ACL is a compiled policy "+
			"(*acl.Declarative): a nil copy read gate makes the copy path read its source "+
			"ungated and unredacted. Wire the real gate, or pass %s to opt out explicitly",
		strings.Join(missing, " and "), strings.Join(optOuts, " / "))
}

// authorizeAndAudit consults the ACL and, on deny, records a
// `denied-write` audit row and returns [*acl.ForbiddenError]. On allow,
// returns nil and the caller proceeds. Called as the first
// non-validation step in every write entry point.
//
// The denied-write audit happens regardless of audit backend
// (Filesystem / Memory / Nop) — forensic posture demands recording
// what was attempted, not just what landed.
//
// When this Manager is an elevated handle (`m.bypassACL` — TKT-D8T148: a
// `rela.bypass_acl(...)` write), the ACL deny is SKIPPED: the write is allowed
// regardless of the principal's grants. Elevation is a property of WHICH
// Manager you hold, not of the context — see Manager.elevated. The real
// principal is still preserved (`principal.From(ctx)`, unchanged) and the
// bypass is recorded (recordACLBypass) so the audit trail is unambiguous about
// which writes were elevated and on whose behalf. We do NOT record a denied-write row
// on the bypass path — there is no denial to record.
func (m *Manager) authorizeAndAudit(ctx context.Context, req acl.WriteRequest) error {
	// Before every skip below: the managed-type rule holds on elevated and
	// cascade handles too.
	if err := refuseManagedWrite(ctx, m, req); err != nil {
		return err
	}
	if m.planning {
		decision := acl.DecideProposal(acl.WithoutLocalRolePrime(ctx), m.deps.ACL, req)
		if !decision.Allow {
			return &acl.ForbiddenError{Decision: decision}
		}
		return nil
	}
	if err := refuseLiveWrite(ctx, m, req); err != nil {
		return err
	}
	if m.cascadeWrite {
		return nil
	}
	if m.bypassACL {
		if !isAffordanceProbe(ctx) {
			m.recordACLBypass(ctx, req)
		}
		return nil
	}
	if !isAffordanceProbe(ctx) {
		// A real write decides on the graph as it is, never on a page's
		// local-role prime (BUG-E2W1LS); a probe is a read and may use it.
		ctx = acl.WithoutLocalRolePrime(ctx)
	}
	decision := m.deps.ACL.AuthorizeWrite(ctx, req)
	if decision.Allow {
		return nil
	}
	if !isAffordanceProbe(ctx) {
		// An affordance PROBE is not an attempted write, so recording it would
		// make the audit log say something untrue. See [withAffordanceProbe].
		m.deps.Audit.Record(deniedWriteRecord(ctx, decision, req))
	}
	return &acl.ForbiddenError{Decision: decision}
}

// affordanceProbeKey marks a context as an AFFORDANCE QUERY: a read-only
// "could this principal do X" question, not an attempted write.
type affordanceProbeKey struct{}

// withAffordanceProbe marks ctx as an affordance query, suppressing audit
// records from the authorization path.
//
// # Why the audit log must not see these
//
// [CopiesForSource] answers "which copies may this principal invoke here" by
// running the REAL authorization path — that is what stops the hint drifting
// from the write. But that path audits its denials, and a denial recorded for
// a question nobody asked makes `op=denied-write` mean "someone looked at a
// page" rather than "someone tried to write and was refused".
//
// A SPA renders an entity view, the view lists copy affordances, and every
// page load appends N rows to an append-only log. Anyone alerting on
// denied-write volume gets paged by ordinary browsing, and the real signal
// drowns. The audit log's whole value is that it does not lie (see
// [Manager.CopyState]'s note on why audit lands after the commit); this keeps
// that true in the other direction.
//
// It suppresses ONLY the record, never the decision: the verdict is computed
// identically and returned identically, so the hint still cannot drift.
//
// The key is typed and unexported, so nothing outside this package can mark a
// real write as a probe.
func withAffordanceProbe(ctx context.Context) context.Context {
	return context.WithValue(ctx, affordanceProbeKey{}, true)
}

// isAffordanceProbe reports whether ctx was marked by [withAffordanceProbe].
func isAffordanceProbe(ctx context.Context) bool {
	v, _ := ctx.Value(affordanceProbeKey{}).(bool)
	return v
}

// transitionGuardRuleKind is the RuleKind of a transition-guard denial.
const transitionGuardRuleKind = "transition-guard"

// mapTransitionError translates a state-machine enforcement error into the
// entitymanager's wire-facing error shape (TKT-E4LW2). A guard denial becomes
// an [*acl.ForbiddenError] (RuleKind "transition-guard") so it flows through
// the same 403 path — and audit row — as any other authorization denial;
// legality and precondition failures pass through unchanged and surface as 422
// validation-class errors at the HTTP boundary. Returns nil for a nil input.
func (m *Manager) mapTransitionError(ctx context.Context, subject acl.Subject, err error) error {
	if err == nil {
		return nil
	}
	var ge *transitions.GuardError
	if errors.As(err, &ge) {
		decision := acl.Decision{
			Allow:    false,
			RuleKind: transitionGuardRuleKind,
			RuleID:   ge.Permission, // the specific right, queryable in audit (RR-F30CZ/N1)
			Reason:   err.Error(),
		}
		m.deps.Audit.Record(deniedWriteRecord(ctx, decision, acl.WriteRequest{Op: acl.OpUpdate, Subject: subject}))
		return &acl.ForbiddenError{Decision: decision}
	}
	return err
}

// recordACLBypass emits one audit row for an elevated (rela.bypass_acl) write.
// It preserves the real triggering principal (so "who really caused this" is
// always answerable, like ruid under sudo) and marks the row acl_bypass=true
// so forensic queries can isolate elevated writes. The op stays the genuine
// write op; the bypass marker rides the Summary alongside the existing
// triggered_by=automation:<name>.
func (m *Manager) recordACLBypass(ctx context.Context, req acl.WriteRequest) {
	var subject *audit.Subject
	switch s := req.Subject.(type) {
	case acl.RelationSubject:
		subject = &audit.Subject{Kind: "relation", RelationType: s.Type, FromID: s.FromID}
	case acl.EntitySubject:
		subject = &audit.Subject{Kind: "entity", Type: s.Type(), ID: s.ID()}
	}
	m.deps.Audit.Record(audit.Stamp(ctx, audit.Record{
		Time:        time.Now().UTC(),
		Op:          audit.OpACLBypass,
		Subject:     subject,
		Principal:   principal.From(ctx),
		TriggeredBy: audit.TriggeredByFrom(ctx),
		AssertedBy:  audit.AssertedByFrom(ctx),
		Summary:     fmt.Sprintf("acl_bypass=true op=%s", req.Op),
	}))
}

// deniedWriteRecord is the `denied-write` audit row for a refused write.
// Subject names the would-be target (entity or relation); Summary carries
// the deny rule_kind / rule_id / reason and the attempted op so jq filters
// can ask "what did Alice try to do?".
func deniedWriteRecord(ctx context.Context, d acl.Decision, req acl.WriteRequest) audit.Record {
	// RR-79HD: surface the target ID (entity ID, or relation
	// from-ID) so forensic queries against the audit log can answer
	// "which specific entity did Alice try to mutate?" without
	// re-parsing the deny summary string. ToID is omitted because
	// RR-F9M9 removed it from RelationSubject.
	var subject *audit.Subject
	switch s := req.Subject.(type) {
	case acl.RelationSubject:
		subject = &audit.Subject{
			Kind:         "relation",
			RelationType: s.Type,
			FromID:       s.FromID,
		}
	case acl.EntitySubject:
		subject = &audit.Subject{
			Kind: "entity",
			Type: s.Type(),
			ID:   s.ID(),
		}
	}
	return audit.Stamp(ctx, audit.Record{
		Time:        time.Now().UTC(),
		Op:          audit.OpDeniedWrite,
		Subject:     subject,
		Principal:   principal.From(ctx),
		TriggeredBy: audit.TriggeredByFrom(ctx),
		AssertedBy:  audit.AssertedByFrom(ctx),
		Summary:     formatDeniedSummary(d, req.Op),
	})
}

// formatDeniedSummary builds the audit Summary for a denied-write row.
// Appends `attribution=[role=X via source, ...]` when the Decision
// carries Attributions so operators can answer "which roles did the
// resolver consider and via which paths" without re-running the
// resolver (AC7). The wire 403 path stays opaque — only audit reads
// Attributions.
func formatDeniedSummary(d acl.Decision, op acl.Op) string {
	base := fmt.Sprintf("denied: %s (rule_kind=%s rule_id=%s) attempted op=%s",
		d.Reason, d.RuleKind, d.RuleID, op)
	if len(d.Attributions) == 0 {
		return base
	}
	parts := make([]string, 0, len(d.Attributions))
	for _, a := range d.Attributions {
		parts = append(parts, fmt.Sprintf("role=%s via %s", a.Role, a.Source.String()))
	}
	return base + " attribution=[" + strings.Join(parts, ", ") + "]"
}
