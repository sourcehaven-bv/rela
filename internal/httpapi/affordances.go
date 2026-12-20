package httpapi

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"

	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/search"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/attachment"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// translateVerb maps a wire-format verb to the [acl.WriteRequest] that
// authorizes it. It is the single construction site for both affordances and
// write handlers; `lint_test.go` forbids `acl.WriteRequest{Op:` elsewhere in
// this package. entityID is empty for per-collection verbs. face is required:
// an affordance must answer the same question the write will, so pass the
// described entity's face; the zero face is correct only for an unfaced entity
// or a per-collection verb.
func translateVerb(verb, entityType, entityID string, face entityPkg.Face) acl.WriteRequest {
	subject := acl.NewEntitySubject(entityType, entityID, face)
	switch verb {
	case "create":
		return acl.WriteRequest{Op: acl.OpCreate, Subject: subject}
	case "update":
		return acl.WriteRequest{Op: acl.OpUpdate, Subject: subject}
	case "delete":
		return acl.WriteRequest{Op: acl.OpDelete, Subject: subject}
	case "rename":
		return acl.WriteRequest{Op: acl.OpRename, Subject: subject}
	}
	panic("httpapi.translateVerb: unknown verb: " + verb)
}

// translateRelationWrite maps an update of a relType edge from fromID (type
// fromType) at tail to the [acl.WriteRequest] [entitymanager.Manager.UpdateRelation]
// authorizes it with, by delegating to [entitymanager.RelationUpdateRequest].
// Its callers decide a write that does not route through entitymanager
// themselves: the conflict-resolve handler, whose write is file-level, and
// the remote conflict gate, whose write the next pull makes. Each must ask
// the manager's question rather than a copy of it.
func translateRelationWrite(
	meta *metamodel.Metamodel, relType, fromType, fromID string, tail entityPkg.Face,
) acl.WriteRequest {
	return entitymanager.RelationUpdateRequest(meta, relType, fromType, fromID, tail)
}

// translateRelationDelete maps the removal of a relType edge whose source is
// fromID at tail to the [acl.WriteRequest] [entitymanager.Manager.DeleteRelation]
// authorizes it with.
func translateRelationDelete(
	meta *metamodel.Metamodel, relType, fromType, fromID string, tail entityPkg.Face,
) acl.WriteRequest {
	return entitymanager.RelationDeleteRequest(meta, relType, fromType, fromID, tail)
}

// translateRelationCreate maps the creation of a relType edge from fromID
// (type fromType) at tail to the [acl.WriteRequest] the manager authorizes it
// with. It delegates to [entitymanager.RelationCreateRequest], which
// [entitymanager.Manager.CreateRelation] itself calls, so a `linkable` hint and
// the write cannot ask different questions.
func translateRelationCreate(
	meta *metamodel.Metamodel, relType, fromType, fromID string, tail entityPkg.Face,
) acl.WriteRequest {
	return entitymanager.RelationCreateRequest(meta, relType, fromType, fromID, tail)
}

// translateFamilyRename maps the rename of an entity of a faced type to the
// [acl.WriteRequest] [entitymanager.Manager.RenameEntity] authorizes it with:
// one family-level subject, never one per stored face.
func translateFamilyRename(entityType, entityID string) acl.WriteRequest {
	return acl.WriteRequest{Op: acl.OpRename, Subject: acl.NewFamilySubject(entityType, entityID)}
}

// affordanceService computes the read-time affordance maps (_actions,
// per-field/relation verdicts) and runs the write-time affordance validation
// that gates field and relation writes. Extracted from App (TKT-N26KLB M5.2):
// it is the shared write-authorization seam every data-entry write funnels
// through.
//
// It holds the ACL and the field-verdict resolver, plus a per-request
// metamodel accessor (meta) — the metamodel can change on reload, so it MUST
// be fetched per call, never captured. The two relation-graph reads it needs
// (getEntity, planEdges) are injected as callbacks rather than pulling
// the relation plumbing in.
//
// IMPORTANT — two invariants this type must preserve:
//   - It shares the SAME acl.ACL instance as the write path
//     (entitymanager). affordances_contract_test.go pins the
//     "_actions[v]==false ⇒ 403 on the write" contract against that shared
//     instance; a divergent ACL here silently breaks it.
//   - acl.WriteRequest is constructed ONLY via the package-level translateVerb
//     / translateRelation* functions in this file (affordances.go); lint_test.go
//     greps this exact filename. Do not methodize those constructors or move
//     them to another file.
type affordanceService struct {
	// acl and resolver are per-call accessors (not captured values): both can be
	// swapped on App after construction (tests do `app.acl = …` /
	// `app.fieldResolver = …`), so a captured copy would go stale. Reading acl
	// live from App is also what structurally guarantees the affordance service
	// uses the SAME acl as the write path — the contract-test invariant.
	acl      func() acl.ACL
	resolver func() FieldVerdictResolver
	store    store.Store
	meta     func() *metamodel.Metamodel
	// family reads the faces of one entity the principal may read
	// ([visibility.Resolver.Family]). `_faces` is built from it.
	family func(ctx context.Context, entityType, id string) (visibility.Family, bool, error)
	// sourceRow reads the raw row of a relation's source, at the edge's
	// tail, for relation-source attribution. It is never served.
	sourceRow func(ctx context.Context, ref entityPkg.Ref) (*entityPkg.Entity, bool)
	// sourceFamily reads the raw row of every face of a relation's source
	// that the principal may READ, for a write gate whose source has no row
	// at the edge's tail. It is never served either. A hidden face is left
	// out so that no gate evaluates a `when:` against it: the verdict would
	// then depend on a row the caller cannot see. relationSources judges the
	// hidden faces on the policy alone instead.
	sourceFamily func(ctx context.Context, id string) ([]*entityPkg.Entity, error)
	// readable keeps the rows of a batch the principal may read
	// ([visibleReader.filterVisible]); linkablePage filters a page's source
	// families through it in one pass.
	readable func(ctx context.Context, rows []*entityPkg.Entity) []*entityPkg.Entity
	// copies lists the copy affordances available from one face (RULING 9's
	// promote / translate buttons). OPTIONAL, unlike the accessors above: nil
	// when the entity manager does not expose the capability, in which case
	// `_copies` is omitted rather than sent empty — see computeCopyOffers.
	// Wired by wireCopies, in production and in the test rebind alike.
	copies      copyOffersFunc
	conversions func(ctx context.Context, entityType, id string) []entitymanager.ConversionOffer
	taskItems   func(ctx context.Context, source *entityPkg.Entity) []entitymanager.TaskItemOffer
	// planEdges is edgeReader.plan: the edge writes one relation wrapper
	// asks for, which this service authorizes one by one.
	planEdges edgePlanner
	// schema and actionConditions back the detail-action affordance
	// (TKT-VVS16W). Live accessors because config reloads and the condition
	// compiler is injected after construction (SetViewConditions). Nil
	// schema offers no detail actions; nil actionConditions offers none
	// that declare a when.
	schema           func() *Schema
	actionConditions func() ViewConditionFunc
}

// perItemVerbs are the verbs computed per entity instance.
var perItemVerbs = []string{"update", "delete", "rename"}

// perCollectionVerbs are the verbs computed for the collection root.
var perCollectionVerbs = []string{"create"}

// computeActions returns the per-item verb verdict map for entity e.
// Every authenticated data-entry request reaches this through the
// router middleware, so the map is always populated for HTTP traffic;
// callers that synthesize their own context (tests, future non-HTTP
// callers) get the same `{verb: bool}` shape evaluated against
// whatever Principal is on ctx, defaulting to `principal.From`'s
// "unknown" sentinel.
func (svc affordanceService) computeActions(ctx context.Context, e *entityPkg.Entity) map[string]bool {
	out := make(map[string]bool, len(perItemVerbs))
	if _, past := asOfFromContext(ctx); past {
		for _, v := range perItemVerbs {
			out[v] = false
		}
		return out
	}
	for _, v := range perItemVerbs {
		if v == "rename" {
			out[v] = svc.renameAllowed(ctx, e)
			continue
		}
		out[v] = svc.acl().AuthorizeWrite(ctx, translateVerb(v, e.Type, e.ID, e.Face)).Allow
	}
	return out
}

// renameAllowed is the rename verdict for e. A rename moves the whole
// family, hidden faces included, so for a faced type the manager authorizes
// it once at family level and so does this; the served face's own grant
// would offer a rename the write refuses. The verdict reads no other face,
// so it cannot disclose one. A faceless type keeps its per-row check. A type
// that generates its ids offers no rename at all, as the manager refuses it.
func (svc affordanceService) renameAllowed(ctx context.Context, e *entityPkg.Entity) bool {
	if def, ok := svc.meta().GetEntityDef(e.Type); !ok || !def.IsManualID() {
		return false
	}
	if len(metamodel.FaceOrderOf(svc.meta(), e.Type)) == 0 {
		return svc.acl().AuthorizeWrite(ctx, translateVerb("rename", e.Type, e.ID, e.Face)).Allow
	}
	return svc.acl().AuthorizeWrite(ctx, translateFamilyRename(e.Type, e.ID)).Allow
}

// computeCollectionActions returns the collection-scope verb verdict
// map for an entity type, currently just `create`.
//
// A faced type has no implicit face to create on, so its `create` is true
// when any declared face is creatable, and each face gets its own
// `create@<face>` key. A create form uses those keys to offer the faces the
// principal may create when its world declares no `create:` face.
func (svc affordanceService) computeCollectionActions(ctx context.Context, entityType string) map[string]bool {
	out := make(map[string]bool, len(perCollectionVerbs))
	faces := metamodel.FaceOrderOf(svc.meta(), entityType)
	_, past := asOfFromContext(ctx)
	for _, v := range perCollectionVerbs {
		if past {
			out[v] = false
			for _, f := range faces {
				out[v+"@"+f] = false
			}
			continue
		}
		if len(faces) == 0 {
			out[v] = svc.acl().AuthorizeWrite(ctx, translateVerb(v, entityType, "", "")).Allow
			continue
		}
		allowed := false
		for _, f := range faces {
			ok := svc.acl().AuthorizeWrite(ctx, translateVerb(v, entityType, "", entityPkg.Face(f))).Allow
			out[v+"@"+f] = ok
			allowed = allowed || ok
		}
		out[v] = allowed
	}
	return out
}

// FieldVerdictResolver decides per-entity affordances for fields, enum
// options, and relation-meta fields. The wire shape it feeds into is
// documented in docs/data-entry/api-reference.md.
//
// v1 ships two implementations:
//
//   - [NopFieldVerdictResolver] — returns zero verdicts; every field,
//     option, and relation is permitted. Default unless
//     RELA_AFFORDANCE_PROFILE selects another.
//   - [DemoFieldVerdictResolver] — a hardcoded fixture against the
//     ticket type, exercising every affordance code path so the SPA
//     work in TKT-G7N5 has an observable end-to-end behavior to test
//     against.
//
// The eventual predicate-engine ticket replaces both with a
// policy-driven implementation that reads acl.yaml. The interface
// shape is intentionally narrow so the swap is mechanical.
type FieldVerdictResolver interface {
	FieldVerdicts(ctx context.Context, e *entityPkg.Entity) FieldVerdicts
	RelationVerdicts(ctx context.Context, e *entityPkg.Entity) RelationVerdicts
	// UnconditionalRelationVerdicts is RelationVerdicts as it holds for
	// every face of e, whatever the face holds: a conditional grant does
	// not allow. A write gate judges a face the caller cannot read by it;
	// see [affordanceService.relationSources].
	UnconditionalRelationVerdicts(ctx context.Context, e *entityPkg.Entity) RelationVerdicts
	// FieldVisibleOnEveryRow reports whether the principal on ctx sees
	// property on every row of entityType. A list may filter and sort only
	// on such a property; see gateListQuery.
	//
	// It is a required method, not an optional capability found by type
	// assertion, because the answer must come from the resolver that redacts:
	// a resolver missing it would otherwise default to "visible" and reopen
	// the hidden-value oracle (BUG-WJSYQT).
	FieldVisibleOnEveryRow(ctx context.Context, entityType, property string) bool
	// FieldValueVisibleOnEveryRow is FieldVisibleOnEveryRow under the
	// rules of a historical snapshot. The change list serves a past value
	// of a property only when it holds (TKT-60J7BMC). Required for the same
	// reason: a missing method must not default to "visible".
	FieldValueVisibleOnEveryRow(ctx context.Context, entityType, property string) bool
	// SearchFieldScope is the search form of FieldVerdicts: what the
	// resolver hides on an entity read, compiled for a search over
	// entityType. Required for the same reason as FieldVisibleOnEveryRow:
	// a resolver that hides fields must never pair with a search that
	// hides nothing. A nil scope means nothing is hidden.
	SearchFieldScope(ctx context.Context, entityType string) (*search.FieldScope, error)
}

// traversalPrimer is the OPTIONAL capability of a [FieldVerdictResolver]
// whose grants evaluate `related(...)` (TKT-205V2N): it answers those for a
// whole page at once and returns a ctx carrying the answers. Only the
// policy-backed resolver has it.
type traversalPrimer interface {
	PrimeTraversals(ctx context.Context, rows []*entityPkg.Entity) context.Context
}

// primeVerdicts primes res for a page of rows so serializing the page costs
// one store query per grant traversal, not one per row. It also primes the
// rows' local roles ([acl.PrimeLocalRoles]), which every `_actions` verb and
// field verdict of a row consults (BUG-E2W1LS). Serializing on the unprimed
// ctx is still correct, only slower.
//
// Read paths only: the local-role prime is a snapshot, and a write made on
// the returned ctx would not be reflected in it.
func primeVerdicts(ctx context.Context, res FieldVerdictResolver, rows []*entityPkg.Entity) context.Context {
	if len(rows) == 0 {
		return ctx
	}
	ids := make([]string, len(rows))
	for i, e := range rows {
		ids[i] = e.ID
	}
	ctx = acl.PrimeLocalRoles(ctx, ids)
	if p, ok := res.(traversalPrimer); ok {
		return p.PrimeTraversals(ctx, rows)
	}
	return ctx
}

// flowRunPrimer is the OPTIONAL capability of a [FieldVerdictResolver] that
// narrows fields while a flow run holds a row (TKT-XI7IDBS): it looks up the
// runs of a whole page at once. Only the policy-backed resolver has it.
type flowRunPrimer interface {
	PrimeFlowRuns(ctx context.Context, rows []*entityPkg.Entity) context.Context
}

// primeFlowRuns primes res for the `_fields` of a page of rows, so the page
// costs one run lookup rather than one per row. It is separate from
// [primeVerdicts] because only a page that builds `_fields` needs it; a
// read that only redacts looks up no runs (see hiddenProperties).
func primeFlowRuns(ctx context.Context, res FieldVerdictResolver, rows []*entityPkg.Entity) context.Context {
	if p, ok := res.(flowRunPrimer); ok && len(rows) > 0 {
		return p.PrimeFlowRuns(ctx, rows)
	}
	return ctx
}

// TransitionResolver is the OPTIONAL sibling of [FieldVerdictResolver] that
// answers state-machine transition verdicts for an entity (TKT-3G93B8). It is
// kept separate — and type-asserted, not embedded — because only the
// policy-backed resolver can answer it; the Nop and Demo resolvers don't
// implement it, so `_transitions` is simply absent under them (the SPA falls
// back to the ordinary enum control). This mirrors the store's optional
// capabilities (e.g. HistoryReader), which are also type-asserted rather than
// forced into the base interface.
//
// The returned map is keyed by property name; each value is the resolved
// outgoing transitions for the ctx principal on e. An empty map means "no
// machine-typed property on this entity" (or no machines wired).
type TransitionResolver interface {
	TransitionVerdicts(ctx context.Context, e *entityPkg.Entity) map[string][]transitions.TransitionVerdict
	// EntryValues returns, per state-machine-typed property of entityType, the
	// value a create must enter at (the machine's Initial/Default — BUG-X1C7S).
	// The create form uses it to lock the field to its initial value. Empty when
	// entityType has no machine-typed property.
	EntryValues(entityType string) map[string]string
}

// RelationVisibilityResolver is the OPTIONAL sibling of [FieldVerdictResolver]
// that answers per-meta-field READ visibility for one relation edge
// (TKT-B1F5Q1). Kept separate and type-asserted (not embedded) for the same
// reason as [TransitionResolver]: only the policy-backed resolver can express a
// relation `visible:` grant, so the Nop and Demo resolvers don't implement it
// and relation meta is emitted un-redacted under them (matching how relations
// behaved before B1F5Q1). This mirrors the store's optional capabilities.
//
// from is the source entity that owns the relation grant block; relType is the
// edge's relation type; metaKeys are the property names actually present on the
// edge about to be serialized (the closed-world deny universe). The result is
// sparse: an absent key means visible, a `false` value means hide that meta key.
type RelationVisibilityResolver interface {
	RelationFieldVerdicts(
		ctx context.Context, from *entityPkg.Entity, relType string, metaKeys []string,
	) map[string]bool
}

// FieldVerdicts carries per-entity field-level affordance decisions.
// All maps use sparse semantics: absence of a key means "default" (the
// permissive default — writable, visible, all options allowed). Only
// deviations need to be populated.
type FieldVerdicts struct {
	// Writable maps fieldName → writable. Absence = writable.
	Writable map[string]bool

	// Visible maps fieldName → visible. Absence = visible. False means
	// the property is omitted from the wire `properties` map AND from
	// `_fields`; the SPA's filter never sees the key.
	Visible map[string]bool

	// Options maps fieldName → optionValue → allowed. Absence of the
	// field OR absence of an option means allowed. Used for enum-typed
	// properties.
	Options map[string]map[string]bool

	// Attribution maps a denied path (field name, or "field=option")
	// to the role/grant that produced the deny. Audit-only — never
	// serialized to the wire. Sparse: only denials appear. Empty for
	// resolvers (Nop / Demo) that don't track attribution.
	Attribution map[string]string
}

// fieldVerdicts overlays schema-intrinsic read-only fields onto the
// policy-derived verdict. Computed properties are materialized for display but
// can never be authored, regardless of ACL role; nor can external refs.
func (svc affordanceService) fieldVerdicts(ctx context.Context, e *entityPkg.Entity) FieldVerdicts {
	return withSchemaReadOnly(svc.meta(), e, svc.resolver().FieldVerdicts(ctx, e))
}

// createFieldVerdictResolver is the OPTIONAL capability of a
// [FieldVerdictResolver] whose verdicts depend on the operation: on a create,
// a role without a `fields:` or `options:` block qualifies by holding create
// rather than update (BUG-Y5UF3K). Only the policy-backed resolver has it;
// the Nop and Demo resolvers answer a create like any other write.
type createFieldVerdictResolver interface {
	CreateFieldVerdicts(ctx context.Context, e *entityPkg.Entity) FieldVerdicts
}

// createFieldVerdicts is [affordanceService.fieldVerdicts] for creating e. Every
// create surface asks it: the create gate, the create dry-run form and a
// history recreate.
func createFieldVerdicts(
	ctx context.Context, res FieldVerdictResolver, meta *metamodel.Metamodel, e *entityPkg.Entity,
) FieldVerdicts {
	if creator, ok := res.(createFieldVerdictResolver); ok {
		return withSchemaReadOnly(meta, e, creator.CreateFieldVerdicts(ctx, e))
	}
	return withSchemaReadOnly(meta, e, res.FieldVerdicts(ctx, e))
}

// withSchemaReadOnly marks the fields of e's type that no principal may author
// read-only on top of v: computed properties, roll-ups and external refs.
//
// Nil: e accepted (v returned unchanged).
func withSchemaReadOnly(meta *metamodel.Metamodel, e *entityPkg.Entity, v FieldVerdicts) FieldVerdicts {
	if e == nil {
		return v
	}
	def, ok := meta.GetEntityDef(e.Type)
	if !ok {
		return v
	}
	v.Writable = maps.Clone(v.Writable)
	if v.Writable == nil {
		v.Writable = map[string]bool{}
	}
	for name, pd := range def.Properties {
		if pd.Computed != "" || pd.Rollup != nil || pd.Type == metamodel.PropertyTypeExternalRef {
			v.Writable[name] = false
		}
	}
	return v
}

// RelationVerdicts carries per-entity relation-level affordance
// decisions. The map is sparse: relation types not listed default to
// fully-permitted ({creatable: true, removable: true} with no
// meta-field restrictions).
type RelationVerdicts struct {
	Types map[string]RelationVerdict
}

// RelationVerdict carries the affordance decision for a single relation
// type. It is the resolver's own type; the zero value (Creatable=false,
// Removable=false, Fields=nil) would deny everything, so callers always
// populate it explicitly.
type RelationVerdict = affordances.RelationVerdict

// AffordanceDenialRule is the stable identifier surfaced in 403
// responses when an affordance validator rejects a write. The full
// rule_id on the wire is "<rule>:<path>" so a UI or audit reader can
// reconstruct what was denied.
//
// Rule names are part of the wire contract — changing them is a wire
// break.
type AffordanceDenialRule string

const (
	RuleFieldHidden          AffordanceDenialRule = "field-affordance:hidden"
	RuleFieldReadOnly        AffordanceDenialRule = "field-affordance:read-only"
	RuleFieldEnumFiltered    AffordanceDenialRule = "field-affordance:enum-filtered"
	RuleRelationNotCreatable AffordanceDenialRule = "relation-affordance:not-creatable"
	RuleRelationNotRemovable AffordanceDenialRule = "relation-affordance:not-removable"
	RuleRelationMetaReadOnly AffordanceDenialRule = "relation-affordance:meta-read-only"
)

// AffordanceDenialError reports why a write was rejected by the
// affordance validator. The rule and path together form the wire
// rule_id (e.g. "field-affordance:hidden:priority"). Reason is a
// short human-readable explanation; UIs surface it as-is.
type AffordanceDenialError struct {
	Rule   AffordanceDenialRule
	Path   string // property name, relation type, or "<relation-type>.<meta-field>"
	Reason string
	// Attribution names the role/grant that produced the deny, for the
	// audit Summary channel (DR-C5). Empty for resolvers that don't
	// track it. Never serialized to the wire 403 body.
	Attribution string
}

// RuleID returns the wire-stable identifier for this denial.
func (d AffordanceDenialError) RuleID() string {
	if d.Path == "" {
		return string(d.Rule)
	}
	return string(d.Rule) + ":" + d.Path
}

// Error makes AffordanceDenialError satisfy the error interface so it can
// flow back through caller chains. The format mirrors RuleID() plus
// the reason.
func (d AffordanceDenialError) Error() string {
	return d.RuleID() + ": " + d.Reason
}

// validateFieldWrite reports the first AffordanceDenialError the proposed
// property writes trigger, or nil. It denies unknown fields (as RuleFieldHidden,
// so they are indistinguishable from hidden ones), hidden fields, read-only
// fields (same-value writes included) and filtered enum options. setKeys and
// unsetKeys are checked against the same rules. setValues is needed only for
// the enum check; an option entry of nil means allowed.
func (svc affordanceService) validateFieldWrite(
	ctx context.Context, e *entityPkg.Entity, setKeys map[string]any, unsetKeys []string,
) *AffordanceDenialError {
	if e == nil {
		return nil
	}
	return checkFieldWrite(svc.meta(), e, svc.fieldVerdicts(ctx, e), setKeys, unsetKeys)
}

// validateEntityWrite is validateFieldWrite followed by validateContentWrite
// when content changes e's body: the whole field check of an update.
func validateEntityWrite(
	ctx context.Context, svc affordanceService, e *entityPkg.Entity,
	setKeys map[string]any, unsetKeys []string, content *string,
) *AffordanceDenialError {
	if denial := svc.validateFieldWrite(ctx, e, setKeys, unsetKeys); denial != nil {
		return denial
	}
	if e == nil || content == nil || *content == e.Content {
		return nil
	}
	return validateContentWrite(ctx, svc, e)
}

// validateContentWrite reports the denial of a change to e's body, or nil.
// The caller asks only when the body changes.
func validateContentWrite(ctx context.Context, svc affordanceService, e *entityPkg.Entity) *AffordanceDenialError {
	if e == nil {
		return nil
	}
	return contentWriteDenial(svc.fieldVerdicts(ctx, e))
}

// contentWriteDenial applies the shared body-write check to verdicts v.
func contentWriteDenial(v FieldVerdicts) *AffordanceDenialError {
	d := affordances.CheckContentWrite(affordances.FieldVerdicts(v))
	if d == nil {
		return nil
	}
	return fieldWriteDenial(d)
}

// validateCreateFieldWrite is validateFieldWrite for a create of e, judged
// against createFieldVerdicts.
func (svc affordanceService) validateCreateFieldWrite(
	ctx context.Context, e *entityPkg.Entity, setKeys map[string]any,
) *AffordanceDenialError {
	if e == nil {
		return nil
	}
	return checkFieldWrite(svc.meta(), e, createFieldVerdicts(ctx, svc.resolver(), svc.meta(), e), setKeys, nil)
}

// checkFieldWrite applies the shared field-write check to verdicts v of e.
func checkFieldWrite(
	meta *metamodel.Metamodel, e *entityPkg.Entity, v FieldVerdicts, setKeys map[string]any, unsetKeys []string,
) *AffordanceDenialError {
	d := affordances.CheckFieldWrite(affordances.FieldVerdicts(v), affordances.DeclaredProperties(meta, e.Type),
		setKeys, unsetKeys)
	if d == nil {
		return nil
	}
	return fieldWriteDenial(d)
}

// fieldWriteDenial maps the shared field-write denial onto the wire type.
// The rule strings are the same; TestFieldWriteRulesMatchWire pins that.
func fieldWriteDenial(d *affordances.FieldWriteError) *AffordanceDenialError {
	return &AffordanceDenialError{
		Rule:        AffordanceDenialRule(d.Rule),
		Path:        d.Path,
		Reason:      d.Reason,
		Attribution: d.Attribution,
	}
}

// writeAffordanceDenialError renders an AffordanceDenialError as the 403
// problem document [writeForbiddenProblem] writes for an ACL deny.
//
// Prefer App.denyAffordance when handler context is available — it
// emits the audit row in addition to writing the response.
func writeAffordanceDenialError(w http.ResponseWriter, r *http.Request, denial AffordanceDenialError) {
	writeForbiddenProblem(w, r, "affordance", denial.RuleID(), denial.Reason)
}

// writeFieldWriteRefused answers a field write the manager refused inside
// its write transaction, after the handler's own check passed: a flow run
// started on the row in between (TKT-XI7IDBS). The answer is the 403 the
// handler's own check gives. The manager has recorded the denied-write
// audit row, so this records none. It reports whether it wrote a response.
func writeFieldWriteRefused(w http.ResponseWriter, r *http.Request, err error) bool {
	d, ok := errors.AsType[*affordances.FieldWriteError](err)
	if !ok {
		return false
	}
	writeAffordanceDenialError(w, r, *fieldWriteDenial(d))
	return true
}

// denyAffordance writes the 403 response AND records a `denied-write`
// audit row attributed to the request principal. Use from every
// affordance-gate site so the audit stream is uniform with ACL
// denials (which the entitymanager emits the same op for).
//
// `target` is the entity the gate fired on — used to populate the
// audit Subject so log readers can attribute the denial. Nil is
// tolerated (subject left empty); callers always have it in practice.
func (a *App) denyAffordance(
	ctx context.Context, w http.ResponseWriter, r *http.Request, target *entityPkg.Entity, denial AffordanceDenialError,
) {
	recordAffordanceDenial(ctx, a.auditSink, target, denial)
	writeAffordanceDenialError(w, r, denial)
}

// recordAffordanceDenial records the `denied-write` audit row of
// App.denyAffordance, for a caller that writes its own 403 body.
func recordAffordanceDenial(
	ctx context.Context, sink audit.Audit, target *entityPkg.Entity, denial AffordanceDenialError,
) {
	var subject *audit.Subject
	if target != nil {
		subject = &audit.Subject{
			Kind: "entity",
			Type: target.Type,
			ID:   target.ID,
		}
	}
	summary := fmt.Sprintf("denied: %s (rule_kind=affordance rule_id=%s)",
		denial.Reason, denial.RuleID())
	if denial.Attribution != "" {
		summary += " attribution=" + denial.Attribution
	}
	sink.Record(audit.Record{
		Time:        time.Now().UTC(),
		Op:          audit.OpDeniedWrite,
		Subject:     subject,
		Principal:   principal.From(ctx),
		TriggeredBy: audit.TriggeredByFrom(ctx),
		AssertedBy:  audit.AssertedByFrom(ctx),
		Summary:     summary,
	})
}

// RelationOp identifies which relation-write operation a caller is
// gating. Pass via App.validateRelationOp.
type RelationOp int

const (
	// RelationOpCreate gates adding an edge of the given type.
	RelationOpCreate RelationOp = iota
	// RelationOpRemove gates removing any edge of the given type.
	RelationOpRemove
)

// relationSource is one judgement a per-relation write gate makes: the
// verdicts of row, or, when unconditional is set, the verdicts that hold for
// every face of row's entity whatever the face holds
// ([FieldVerdictResolver.UnconditionalRelationVerdicts]). The second stands
// for the faces the principal cannot read. row is the audit subject of a
// denial either way.
type relationSource struct {
	row           *entityPkg.Entity
	unconditional bool
}

// relationSources returns what gates a per-relation write of relType: the edge's
// source, which is the path entity for an outgoing edge and peer for an incoming
// one. peer is the tail row an existing or new incoming edge carries. An edge
// with no source row at its tail belongs to the whole source family, and every
// declared face must permit the write; an outgoing content-scoped edge is judged
// on the served face alone. A peer with no readable row falls back to the path
// entity, so a hidden peer is judged as a missing one. A read fault is returned:
// the caller must not write on a guess.
func (svc affordanceService) relationSources(
	ctx context.Context, pathEntity *entityPkg.Entity, peer entityPkg.Ref, direction, relType string,
) ([]relationSource, error) {
	if direction != string(DirectionIncoming) {
		if pathEntity == nil || metamodel.IsContentScoped(svc.meta(), relType) || !svc.faced(pathEntity) {
			return []relationSource{{row: pathEntity}}, nil
		}
		return svc.ownFamilySources(ctx, pathEntity)
	}
	if src, ok := svc.sourceRow(ctx, peer); ok {
		return []relationSource{{row: src}}, nil
	}
	family, err := svc.sourceFamily(ctx, peer.ID)
	if err != nil {
		return nil, fmt.Errorf("reading relation source %s: %w", peer.ID, err)
	}
	if len(family) == 0 {
		return []relationSource{{row: pathEntity}}, nil
	}
	return svc.familySources(ctx, family), nil
}

// faced reports whether e's type declares faces.
func (svc affordanceService) faced(e *entityPkg.Entity) bool {
	return len(metamodel.FaceOrderOf(svc.meta(), e.Type)) > 0
}

// ownFamilySources is [affordanceService.familySources] for an identity edge
// from e, a faced path entity. e is judged as the request holds it, which
// for a create is the only row there is; its other faces are read.
func (svc affordanceService) ownFamilySources(ctx context.Context, e *entityPkg.Entity) ([]relationSource, error) {
	var family []*entityPkg.Entity
	if e.ID != "" {
		var err error
		if family, err = svc.sourceFamily(ctx, e.ID); err != nil {
			return nil, fmt.Errorf("reading relation source %s: %w", e.ID, err)
		}
	}
	family = slices.DeleteFunc(family, func(f *entityPkg.Entity) bool { return f.Face == e.Face })
	return svc.familySources(ctx, append([]*entityPkg.Entity{e}, family...)), nil
}

// familySources returns the judgements an edge owned by a whole faced entity
// needs. family holds the rows of that entity the principal can read and is
// not empty.
//
// A face is judged on its row when the principal can read the row. Every
// other face is judged on the policy alone: one unconditional source stands
// for them all. A face the principal reads unconditionally and that has no
// row does not exist, so it needs no judgement. Which faces get the
// unconditional judgement depends on the grants only, never on a row the
// principal cannot read, so the verdict neither discloses a hidden face nor
// skips a `when:` that would deny on it.
func (svc affordanceService) familySources(ctx context.Context, family []*entityPkg.Entity) []relationSource {
	out := make([]relationSource, 0, len(family)+1)
	for _, e := range family {
		out = append(out, relationSource{row: e})
	}
	if svc.hasUnreadFace(ctx, family) {
		out = append(out, relationSource{row: family[0], unconditional: true})
	}
	return out
}

// hasUnreadFace reports whether the type of family declares a face that is
// not in family and that the principal does not read unconditionally. Such a
// face may hold a row the principal cannot see. family holds the readable
// rows of one entity and is not empty.
func (svc affordanceService) hasUnreadFace(ctx context.Context, family []*entityPkg.Entity) bool {
	typ := family[0].Type
	read := readGateFromContext(ctx).ReadQuery(ctx, typ)
	for _, name := range metamodel.FaceOrderOf(svc.meta(), typ) {
		face := entityPkg.Face(name)
		if slices.ContainsFunc(family, func(e *entityPkg.Entity) bool { return e.Face == face }) {
			continue
		}
		if read.ReadsEveryRow(face) {
			continue
		}
		return true
	}
	return false
}

// verdictsOf resolves the relation verdicts src stands for.
func (svc affordanceService) verdictsOf(ctx context.Context, src relationSource) RelationVerdicts {
	if src.unconditional {
		return svc.resolver().UnconditionalRelationVerdicts(ctx, src.row)
	}
	return svc.resolver().RelationVerdicts(ctx, src.row)
}

// linkableFrom reports whether the principal may create a relType edge from row
// to the entity on the request path. It runs the same two gates a PATCH runs for
// an incoming add: the affordance gate over [affordanceService.relationSources]
// and the ACL request of [translateRelationCreate]. It is a hint; the write
// re-authorizes. row must be a served row. Cost per row is one source read, one
// verdict call per source and one AuthorizeWrite.
func (svc affordanceService) linkableFrom(
	ctx context.Context, row *entityPkg.Entity, relType string, scope metamodel.RelationScope,
) bool {
	var tail entityPkg.Face
	if scope.IsContent() {
		tail = row.Face
	}
	sources, err := svc.relationSources(ctx, nil, entityPkg.Ref{ID: row.ID, Face: tail},
		string(DirectionIncoming), relType)
	if err != nil {
		return false
	}
	for _, src := range sources {
		if src.row == nil {
			return false
		}
	}
	if _, denial := svc.relationOpDenial(ctx, sources, relType, RelationOpCreate); denial != nil {
		return false
	}
	req := translateRelationCreate(svc.meta(), relType, row.Type, row.ID, tail)
	return svc.acl().AuthorizeWrite(ctx, req).Allow
}

// relationOpDenial is [affordanceService.validateRelationOp] over every
// source [affordanceService.relationSources] returned. It reports the first
// denial and the row that produced it, which is the write's audit subject.
func (svc affordanceService) relationOpDenial(
	ctx context.Context, sources []relationSource, relType string, op RelationOp,
) (*entityPkg.Entity, *AffordanceDenialError) {
	for _, src := range sources {
		if denial := svc.validateRelationOp(ctx, src, relType, op); denial != nil {
			return src.row, denial
		}
	}
	return nil, nil
}

// relationMetaDenial is [affordanceService.validateRelationMetaWrite] over
// every source, like [affordanceService.relationOpDenial].
func (svc affordanceService) relationMetaDenial(
	ctx context.Context, sources []relationSource, relType string, meta map[string]any, metaUnset []string,
) (*entityPkg.Entity, *AffordanceDenialError) {
	for _, src := range sources {
		if denial := svc.validateRelationMetaWrite(ctx, src, relType, meta, metaUnset); denial != nil {
			return src.row, denial
		}
	}
	return nil, nil
}

// validateRelationOp reports the first AffordanceDenialError that the
// proposed relation operation triggers. Returns nil when permitted.
// `relType` is the canonical relation type; `op` selects between
// create / remove. The verdict is per-relation-type uniform —
// per-link affordances are predicate territory.
func (svc affordanceService) validateRelationOp(
	ctx context.Context, src relationSource, relType string, op RelationOp,
) *AffordanceDenialError {
	if src.row == nil {
		return nil
	}
	aclOp := acl.OpDelete
	if op == RelationOpCreate {
		aclOp = acl.OpCreate
	}
	d := affordances.CheckRelationOp(affordances.RelationVerdicts(svc.verdictsOf(ctx, src)), relType, aclOp)
	if d == nil {
		return nil
	}
	return fieldWriteDenial(d)
}

// validateRelationsModernAffordances reports the first AffordanceDenialError
// that any relation diff of the unified-PATCH modern body triggers. It diffs
// against current edges to find true adds and removes, and checks per-edge
// meta against [affordances.RelationVerdict.Fields]. It runs before
// [writeHandler.applyRelationsModern], and returns nil when every operation is
// permitted, a *AffordanceDenialError for a denial, and any other error when a
// source row cannot be read. renumber is passed to
// [affordanceService.validateRelationOps].
func (svc affordanceService) validateRelationsModernAffordances(
	ctx context.Context, entityID string, e *entityPkg.Entity,
	desired map[string]v1.RelationsUpdate, renumber renumberGate,
) error {
	if e == nil || len(desired) == 0 {
		return nil
	}
	meta := svc.meta()
	for bodyKey, upd := range desired {
		if !upd.DataPresent && !upd.Delta {
			continue
		}
		canonical, incoming, ok := resolveDirection(meta, bodyKey)
		if !ok {
			continue
		}
		var ops []edgeOp
		if entityID == "" {
			ops = newEdgeOps(upd, incoming)
		} else {
			var err error
			ops, err = svc.planEdges(ctx, entityID, e.Face, canonical, incoming, upd,
				"/relations/"+v1.JSONPointerEscape(bodyKey))
			if err != nil {
				return err
			}
		}
		if err := svc.validateRelationOps(ctx, e, canonical, incoming, ops, renumber); err != nil {
			return err
		}
	}
	return nil
}

// newEdgeOps is the plan for a wrapper on an entity being created.
func newEdgeOps(upd v1.RelationsUpdate, incoming bool) []edgeOp {
	refs := upd.Upserts()
	ops := make([]edgeOp, len(refs))
	for i, ref := range refs {
		peer := peerAddress(ref.ID, incoming)
		s := edgeSlot{peer: peer.ID()}
		if named, ok := peer.Named(); ok {
			s.tail = named.Face
		}
		ops[i] = edgeOp{slot: s, ref: ref}
	}
	return ops
}

// renumberGate judges the renumber an update of the stored edge at key with
// meta may cause, and returns a refusal as an error ([bulkRenumberGate]).
type renumberGate func(ctx context.Context, key entityPkg.RelationKey, meta map[string]any) error

// validateRelationOps authorizes the planned writes of one relation type.
// The source of an incoming edge is the peer at the edge's tail; see
// [affordanceService.relationSources]. renumber judges each update of a
// stored edge. Nil: accepted, for a create, which updates no stored edge.
func (svc affordanceService) validateRelationOps(
	ctx context.Context, e *entityPkg.Entity, canonical string, incoming bool, ops []edgeOp, renumber renumberGate,
) error {
	direction := ""
	if incoming {
		direction = string(DirectionIncoming)
	}
	for _, op := range ops {
		sources, err := svc.relationSources(ctx, e, entityPkg.Ref{ID: op.slot.peer, Face: op.slot.tail},
			direction, canonical)
		if err != nil {
			return err
		}
		switch {
		case op.remove:
			if _, denial := svc.relationOpDenial(ctx, sources, canonical, RelationOpRemove); denial != nil {
				return denial
			}
			continue
		case op.existing == nil:
			if _, denial := svc.relationOpDenial(ctx, sources, canonical, RelationOpCreate); denial != nil {
				return denial
			}
		}
		meta := op.ref.Meta
		if op.existing != nil {
			meta = entitymanager.ChangedRelationMeta(meta, op.existing.Properties)
		}
		if _, denial := svc.relationMetaDenial(ctx, sources, canonical, meta, op.ref.MetaUnset); denial != nil {
			return denial
		}
		if op.existing != nil && renumber != nil {
			if err := renumber(ctx, op.existing.Identity(), meta); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateRelationMetaWrite reports the first AffordanceDenialError that
// the proposed relation-meta writes trigger. Set+unset are both
// treated as writes (F16). Returns nil when permitted.
//
// `meta` is the proposed property map; `metaUnset` lists keys being
// removed. When the meta grants are an allowlist (MetaClosed), a key the
// metamodel does not declare and no grant names is refused like any other
// key no role grants. Otherwise an unknown key is left to the relation
// validation, which warns about it.
func (svc affordanceService) validateRelationMetaWrite(
	ctx context.Context, src relationSource, relType string, meta map[string]any, metaUnset []string,
) *AffordanceDenialError {
	if src.row == nil {
		return nil
	}
	v := svc.verdictsOf(ctx, src)
	rv, ok := v.Types[relType]
	if !ok {
		return nil
	}
	deny := func(key string) *AffordanceDenialError {
		if !rv.MetaWritable(key) {
			return &AffordanceDenialError{
				Rule:        RuleRelationMetaReadOnly,
				Path:        relType + "." + key,
				Reason:      fmt.Sprintf("meta field %q on relation %q is not writable", key, relType),
				Attribution: rv.Attribution["fields."+key],
			}
		}
		return nil
	}
	for k := range meta {
		if d := deny(k); d != nil {
			return d
		}
	}
	for _, k := range metaUnset {
		if d := deny(k); d != nil {
			return d
		}
	}
	return nil
}

// computeFieldAffordances returns the sparse `_fields` wire map for
// entity e: only fields whose verdict deviates from the permissive
// default appear. Hidden fields (Visible[name] == false) are absent
// from the returned map AND must be omitted from the entity's
// Properties by the caller — they are doubly-invisible to the client.
//
// Empty input verdicts yield an empty (non-nil) map so the wire shape
// is consistent: `_fields: {}` under the nop resolver, sparse entries
// under any other.
func (svc affordanceService) computeFieldAffordances(
	ctx context.Context, e *entityPkg.Entity,
) map[string]v1.FieldAffordance {
	return computeFieldAffordancesFrom(svc.fieldVerdicts(ctx, e))
}

// computeFieldAffordancesFrom is computeFieldAffordances given an
// already-resolved verdict set, so callers that need the verdicts for more
// than one thing (e.g. _fields + _attachments) resolve them once.
func computeFieldAffordancesFrom(v FieldVerdicts) map[string]v1.FieldAffordance {
	out := make(map[string]v1.FieldAffordance)

	for name, writable := range v.Writable {
		if writable {
			continue
		}
		if !v.Visible[name] && v.isHidden(name) {
			continue
		}
		entry := out[name]
		f := false
		entry.Writable = &f
		out[name] = entry
	}

	for name, opts := range v.Options {
		if v.isHidden(name) {
			continue
		}
		var falseOpts map[string]bool
		for opt, allowed := range opts {
			if allowed {
				continue
			}
			if falseOpts == nil {
				falseOpts = make(map[string]bool)
			}
			falseOpts[opt] = false
		}
		if falseOpts == nil {
			continue
		}
		entry := out[name]
		entry.Options = falseOpts
		out[name] = entry
	}

	return out
}

// IsWritable reports whether name is writable. The default is true —
// absent or true-valued entries both yield true; only explicit false
// values are denials.
func (v FieldVerdicts) IsWritable(name string) bool {
	writable, ok := v.Writable[name]
	return !ok || writable
}

// IsVisible reports whether name is visible. The default is true —
// absent or true-valued entries both yield true; only explicit false
// values hide the field.
func (v FieldVerdicts) IsVisible(name string) bool {
	visible, ok := v.Visible[name]
	return !ok || visible
}

// IsOptionAllowed reports whether option `opt` is allowed for the
// enum-typed field `name`. The default is allowed — absent or
// true-valued entries both yield true; only explicit false values
// filter the option out.
func (v FieldVerdicts) IsOptionAllowed(name, opt string) bool {
	opts, ok := v.Options[name]
	if !ok {
		return true
	}
	allowed, ok := opts[opt]
	return !ok || allowed
}

// isHidden reports whether v marks name as hidden. Returns false for
// the absent-key case (default is visible). Internal sibling to
// [FieldVerdicts.IsVisible] — kept for the existing callers that
// phrase the check in the negative form.
func (v FieldVerdicts) isHidden(name string) bool { return !v.IsVisible(name) }

// hiddenProperties returns the set of property names that should be
// stripped from v1.Entity.Properties before serialization. Caller uses
// this to enforce the omit-on-hidden invariant. It reads only Visible, so
// it asks under [affordances.ForVisibility] and a list row looks up no flow
// runs.
func (svc affordanceService) hiddenProperties(ctx context.Context, e *entityPkg.Entity) map[string]struct{} {
	v := svc.resolver().FieldVerdicts(affordances.ForVisibility(ctx), e)
	if len(v.Visible) == 0 {
		return nil
	}
	out := make(map[string]struct{})
	for name, visible := range v.Visible {
		if !visible {
			out[name] = struct{}{}
		}
	}
	return out
}

// redactedPropertyNames returns the sorted names of properties withheld by
// field-level ACL, for the `_redacted` wire field (DEC-T0XIWQ). Always
// non-nil — an empty slice is the closed-world "evaluated, nothing redacted"
// signal, distinct from `_redacted` being absent entirely (a shape that
// carries no write affordances, e.g. a list row).
//
// Takes already-resolved verdicts rather than re-resolving so a caller that
// has them (attachEntityAffordances) pays for one FieldVerdicts call, not two.
func redactedPropertyNames(v FieldVerdicts) []string {
	out := make([]string, 0, len(v.Visible))
	for name, visible := range v.Visible {
		if !visible {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// computeRelationAffordances returns the sparse `_relations` wire map
// for entity e. Only relation types with at least one deviation
// (creatable=false, removable=false, or any meta-field writable=false)
// appear in the map. Default-permissive types are absent — the SPA's
// "no entry = default" path handles them.
func (svc affordanceService) computeRelationAffordances(
	ctx context.Context, e *entityPkg.Entity,
) map[string]v1.RelationAffordance {
	v := svc.outgoingRelationVerdicts(ctx, e)
	out := make(map[string]v1.RelationAffordance)
	for relType, rv := range v.Types {
		var entry v1.RelationAffordance
		emit := false
		if !rv.Creatable {
			f := false
			entry.Creatable = &f
			emit = true
		}
		if !rv.Removable {
			f := false
			entry.Removable = &f
			emit = true
		}
		var fields map[string]v1.FieldAffordance
		for metaField, writable := range rv.Fields {
			if writable {
				continue
			}
			if fields == nil {
				fields = make(map[string]v1.FieldAffordance)
			}
			f := false
			fields[metaField] = v1.FieldAffordance{Writable: &f}
		}
		if fields != nil {
			entry.Fields = fields
			emit = true
		}
		if emit {
			out[relType] = entry
		}
	}
	return out
}

// outgoingRelationVerdicts is the verdict per relation type for an edge
// from e, as the write gate judges it ([affordanceService.relationSources]):
// a content-scoped type on e alone, an identity-scoped type from a faced e
// over every source of its family. A dimension is allowed only when every
// source allows it. A family read fault denies every identity-scoped type,
// as the write would fail.
func (svc affordanceService) outgoingRelationVerdicts(ctx context.Context, e *entityPkg.Entity) RelationVerdicts {
	own := svc.resolver().RelationVerdicts(ctx, e)
	if !svc.faced(e) {
		return own
	}
	meta := svc.meta()
	identity := func(relType string) bool { return !metamodel.IsContentScoped(meta, relType) }
	out := RelationVerdicts{Types: map[string]RelationVerdict{}}
	for relType, rv := range own.Types {
		if !identity(relType) {
			out.Types[relType] = rv
		}
	}
	sources, err := svc.ownFamilySources(ctx, e)
	if err != nil {
		for relType := range meta.Relations {
			if identity(relType) {
				out.Types[relType] = RelationVerdict{}
			}
		}
		return out
	}
	for _, src := range sources {
		v := own
		if src.row != e || src.unconditional {
			v = svc.verdictsOf(ctx, src)
		}
		for relType, rv := range v.Types {
			if !identity(relType) {
				continue
			}
			acc, seen := out.Types[relType]
			if !seen {
				acc = RelationVerdict{Creatable: true, Removable: true}
			}
			out.Types[relType] = andRelationVerdict(acc, rv)
		}
	}
	return out
}

// andRelationVerdict is v allowing a dimension only where o allows it too.
func andRelationVerdict(v, o RelationVerdict) RelationVerdict {
	out := RelationVerdict{
		Creatable:  v.Creatable && o.Creatable,
		Removable:  v.Removable && o.Removable,
		MetaClosed: v.MetaClosed || o.MetaClosed,
	}
	if len(v.Attribution)+len(o.Attribution) > 0 {
		out.Attribution = maps.Clone(o.Attribution)
		if out.Attribution == nil {
			out.Attribution = map[string]string{}
		}
		maps.Copy(out.Attribution, v.Attribution)
	}
	for _, fields := range []map[string]bool{v.Fields, o.Fields} {
		for field := range fields {
			if out.Fields == nil {
				out.Fields = map[string]bool{}
			}
			out.Fields[field] = v.MetaWritable(field) && o.MetaWritable(field)
		}
	}
	return out
}

// copyVisibleProperties returns a fresh map of the entity's properties
// with hidden names filtered out, ready to ship on a per-row wire
// surface (cards/list rows in v1.ViewEntity._props). Shallow copy: each
// value points at the same underlying object as e.Properties[k], which
// is fine because the response is JSON-marshaled before the caller can
// alias anything (TKT-IHC7D).
//
// Mirrors stripHiddenProperties's hidden-property contract but returns
// a new map instead of mutating an existing v1.Entity — the per-row
// case never goes through v1.Entity, so the in-place strip pattern
// doesn't fit.
func (svc affordanceService) copyVisibleProperties(ctx context.Context, e *entityPkg.Entity) map[string]any {
	hidden := svc.hiddenProperties(ctx, e)
	out := make(map[string]any, len(e.Properties))
	for k, v := range e.Properties {
		if _, h := hidden[k]; h {
			continue
		}
		out[k] = v
	}
	return out
}

// stripHiddenProperties removes hidden field names from result.Properties
// in-place. Centralizes the "hidden = omitted from wire" invariant so
// every entity-returning response (GET, PATCH, POST, clone, action,
// includes) honors it consistently.
//
// Also rewrites `_title` to the entity ID when the entity-type's
// display property is hidden — otherwise the display title would leak
// the hidden value through the wire's secondary channel.
func (svc affordanceService) stripHiddenProperties(ctx context.Context, e *entityPkg.Entity, result *v1.Entity) {
	hidden := svc.hiddenProperties(ctx, e)
	for name := range hidden {
		delete(result.Properties, name)
	}
	if len(hidden) == 0 {
		return
	}
	def, ok := svc.meta().Entities[e.Type]
	if !ok {
		return
	}
	primary := def.GetPrimaryProperty()
	if primary == "" {
		return
	}
	if _, hiddenPrimary := hidden[primary]; hiddenPrimary {
		result.Title = e.ID
	}
}

// visibleRelationMeta returns an edge's meta map with keys hidden by the
// relation `visible:` grants of the source entity from removed. It never mutates
// meta: it returns a copy when it redacts and the input otherwise, so treat the
// result as read-only. Without a [RelationVisibilityResolver] it returns meta
// unchanged. Under a historical-subject ctx the resolver fails closed; a holder
// of history:read-redacted must skip this call at the handler.
func (svc affordanceService) visibleRelationMeta(
	ctx context.Context, from *entityPkg.Entity, relType string, meta map[string]any,
) map[string]any {
	rv, ok := svc.resolver().(RelationVisibilityResolver)
	if !ok || len(meta) == 0 || from == nil {
		return meta
	}
	keys := make([]string, 0, len(meta))
	for k := range meta {
		keys = append(keys, k)
	}
	hidden := rv.RelationFieldVerdicts(ctx, from, relType, keys)
	if len(hidden) == 0 {
		return meta
	}
	out := make(map[string]any, len(meta))
	for k, v := range meta {
		if h, ok := hidden[k]; ok && !h {
			continue
		}
		out[k] = v
	}
	return out
}

// visibleRelationMetaIncoming redacts an incoming edge's meta against the edge's
// true source, the peer's row at the edge's tail. It fails closed: when the
// resolver can redact and the peer cannot be fetched, it drops the whole meta
// map rather than judge it by the path entity's type and leak it.
func (svc affordanceService) visibleRelationMetaIncoming(
	ctx context.Context, peer entityPkg.Ref, relType string, meta map[string]any,
) map[string]any {
	if len(meta) == 0 {
		return meta
	}
	if _, canRedact := svc.resolver().(RelationVisibilityResolver); !canRedact {
		return meta
	}
	src, ok := svc.sourceRow(ctx, peer)
	if !ok {
		return map[string]any{}
	}
	return svc.visibleRelationMeta(ctx, src, relType, meta)
}

// redactRelationMetaStrip reassigns one strip's `rel["meta"]` to the redacted copy
// (TKT-B1F5Q1) — the shared relation-meta redaction chokepoint both live handlers
// route through. The strip is the single source of truth for whether the edge is
// incoming: an outgoing edge resolves the grant against pathEntity; an incoming
// edge resolves against its peer (s.peer), failing closed if the peer is gone
// ([affordanceService.visibleRelationMetaIncoming]). Do NOT reintroduce an
// `incoming` parameter alongside s.incoming — a caller that disagreed with the
// strip could route an incoming edge down the outgoing branch and silently
// under-redact against the wrong-type pathEntity instead of failing closed
// (RR-B1F5-N3).
func (svc affordanceService) redactRelationMetaStrip(
	ctx context.Context, s relationMetaStrip, pathEntity *entityPkg.Entity, relType string,
) {
	meta, _ := s.rel["meta"].(map[string]any)
	if s.incoming {
		s.rel["meta"] = svc.visibleRelationMetaIncoming(ctx, s.peer, relType, meta)
		return
	}
	s.rel["meta"] = svc.visibleRelationMeta(ctx, pathEntity, relType, meta)
}

// transitionReadOnly is the `_transitions` reason of a move on a property the
// field verdicts make read-only.
const transitionReadOnly = "read-only"

// computeTransitions returns the `_transitions` wire map: the outgoing
// transitions of each state-machine property of e for the ctx principal. It
// returns nil without a [TransitionResolver] or machine property, and an empty
// map when no machine covers e's type. A property fieldVerdicts hides is omitted,
// because its transitions would leak its value. A read-only property keeps its
// transitions, each not allowed with reason [transitionReadOnly].
func (svc affordanceService) computeTransitions(
	ctx context.Context, e *entityPkg.Entity, fieldVerdicts FieldVerdicts,
) map[string][]v1.Transition {
	tr, ok := svc.resolver().(TransitionResolver)
	if !ok {
		return nil
	}
	verdicts := tr.TransitionVerdicts(ctx, e)
	out := make(map[string][]v1.Transition, len(verdicts))
	for prop, vs := range verdicts {
		if !fieldVerdicts.IsVisible(prop) {
			continue
		}
		writable := fieldVerdicts.IsWritable(prop)
		wire := make([]v1.Transition, 0, len(vs))
		for _, v := range vs {
			t := v1.Transition{
				To:      v.To,
				Label:   v.Label,
				Guard:   v.Guard,
				Allowed: v.Allowed,
				Reason:  string(v.Reason),
			}
			if !writable && t.Allowed {
				t.Allowed, t.Reason = false, transitionReadOnly
			}
			wire = append(wire, t)
		}
		out[prop] = wire
	}
	return out
}

// applyCreateLock locks every state-machine field of a create-candidate response
// to its entry value: it pins the property, marks it read-only in _fields, and
// drops it from _transitions. It is a no-op without entry values or machine
// fields, and runs only on the create dry-run path. A machine field hidden by
// field visibility is skipped so it is not re-leaked; the real create still
// rejects a non-entry value.
func (svc affordanceService) applyCreateLock(
	ctx context.Context, result *v1.Entity, candidate *entityPkg.Entity,
) {
	tr, ok := svc.resolver().(TransitionResolver)
	if !ok {
		return
	}
	entries := tr.EntryValues(candidate.Type)
	if len(entries) == 0 {
		return
	}
	fieldVerdicts := svc.fieldVerdicts(ctx, candidate)
	fields := map[string]v1.FieldAffordance{}
	if result.FieldAffordances != nil {
		fields = *result.FieldAffordances
	}
	if result.Properties == nil {
		result.Properties = map[string]any{}
	}
	for prop, entry := range entries {
		if !fieldVerdicts.IsVisible(prop) {
			continue
		}
		result.Properties[prop] = entry
		locked := false
		fa := fields[prop]
		fa.Writable = &locked
		fields[prop] = fa
		if result.Transitions != nil {
			delete(*result.Transitions, prop)
		}
	}
	result.FieldAffordances = &fields
}

// attachEntityAffordances writes the per-entity `_fields` and
// `_relations` wire maps onto result. Called by paths that return a
// per-entity response (GET, PATCH, POST, clone, action) — list rows
// and includes get App.stripHiddenProperties only.
func (svc affordanceService) attachEntityAffordances(ctx context.Context, e *entityPkg.Entity, result *v1.Entity) {
	verdicts := svc.fieldVerdicts(ctx, e)
	fields := computeFieldAffordancesFrom(verdicts)
	relations := svc.computeRelationAffordances(ctx, e)
	result.FieldAffordances = &fields
	result.RelationAffordances = &relations
	redacted := redactedPropertyNames(verdicts)
	result.Redacted = &redacted
	result.Updated = updatedWhenWhole(e.UpdatedAt, len(redacted) == 0 && len(e.Inaccessible) == 0)
	if _, past := asOfFromContext(ctx); past {
		faces := svc.computeFaces(ctx, e)
		result.Faces = &faces
		attachments := map[string][]v1.Attachment{}
		result.Attachments = &attachments
		return
	}
	if transitions := svc.computeTransitions(ctx, e, verdicts); transitions != nil {
		result.Transitions = &transitions
	}
	if offers := svc.computeCopyOffers(ctx, e); offers != nil {
		result.Copies = &offers
	}
	if offers := computeConversionOffers(ctx, svc, e); offers != nil {
		result.Conversions = &offers
	}
	if offers := computeTaskItemOffers(ctx, svc, e); offers != nil {
		result.TaskItemConversions = &offers
	}
	if detail := svc.computeDetailActions(ctx, e); detail != nil {
		if result.Actions == nil {
			result.Actions = make(map[string]bool, len(detail))
		}
		maps.Copy(result.Actions, detail)
	}
	faces := svc.computeFaces(ctx, e)
	result.Faces = &faces
	attachments := svc.computeAttachments(ctx, e, result.Self, verdicts)
	result.Attachments = &attachments
}

// computeAttachments returns per-property attachment metadata for an entity,
// keyed by `file`-type property name, as a list per property. Only properties
// that carry a file appear. It rides per-entity responses, never list rows.
// selfHref is the entity's `_self` link; each download href is that plus
// `/_attachments/{property}/{fileName}`. With an empty selfHref the entry is
// omitted rather than emitted as a broken link.
func (svc affordanceService) computeAttachments(
	ctx context.Context, e *entityPkg.Entity, selfHref string, verdicts FieldVerdicts,
) map[string][]v1.Attachment {
	out := make(map[string][]v1.Attachment)
	if selfHref == "" {
		return out
	}
	infos, err := svc.store.ListFamilyAttachments(ctx, e.ID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && !errors.Is(ctx.Err(), context.Canceled) {
			slog.Warn("dataentry: list attachments for serialization failed",
				"err", err, "entity", e.ID)
		}
		return out
	}
	for _, info := range attachment.FaceAttachments(e, infos) {
		if !verdicts.IsVisible(info.Property) {
			continue
		}
		out[info.Property] = append(out[info.Property], v1.Attachment{
			ID:          info.FileName,
			FileName:    info.FileName,
			Size:        info.Size,
			ContentType: contentTypeForFilename(info.FileName),
			SHA256:      info.SHA256,
			Href:        selfHref + "/_attachments/" + info.Property + "/" + url.PathEscape(info.FileName),
		})
	}
	return out
}

// computeFaces lists the entity's other content states the principal may read.
// Face existence and readability are data, so they come from
// [visibility.Resolver.Family], which runs the same gates a GET of each face
// runs. World-read is not checked; it is a global grant the client has from
// `/_schema`. It runs on per-entity responses only. It returns an empty non-nil
// slice when there is no other readable face.
func (svc affordanceService) computeFaces(
	ctx context.Context, e *entityPkg.Entity,
) []v1.Face {
	out := []v1.Face{}
	if e == nil || svc.store == nil {
		return out
	}
	m := svc.meta()
	if m == nil {
		return out
	}
	def, ok := m.GetEntityDef(e.Type)
	if !ok {
		return out
	}
	if svc.family == nil || !otherFaceGranted(ctx, def, e) {
		return out
	}
	fam, ok, err := svc.family(ctx, e.Type, e.ID)
	if err != nil {
		if !errors.Is(ctx.Err(), context.Canceled) {
			slog.Warn("dataentry: reading an entity's faces failed", "id", e.ID, "err", err)
		}
		return out
	}
	if !ok {
		return out
	}
	for _, f := range fam.Faces {
		stored := f.String()
		if f == e.Face {
			continue
		}
		if _, declared := def.Faces[stored]; !declared {
			continue
		}
		out = append(out, v1.Face{
			Face:  stored,
			Label: metamodel.FaceLabel(m, e.Type, stored),
			Ref:   faceRef(e, stored),
		})
	}
	slices.SortFunc(out, func(a, b v1.Face) int { return cmp.Compare(a.Face, b.Face) })
	return out
}

// otherFaceGranted reports whether the principal's `type@face` grant admits
// any declared face of e's type other than the one served. Without one there
// is nothing to list, so computeFaces skips the family read: a faceless type,
// or a principal confined to one face, costs no store read.
func otherFaceGranted(ctx context.Context, def *metamodel.EntityDef, e *entityPkg.Entity) bool {
	for name := range def.Faces {
		if name != e.Face.String() && faceReadable(ctx, e.Type, entityPkg.Face(name)) {
			return true
		}
	}
	return false
}

// faceRef spells the explicit address of e's face at the stored coordinate:
// `ID@<declared name>`, or the bare id when the coordinate has no declared
// name. See [v1.Face.Ref].
func faceRef(e *entityPkg.Entity, stored string) string {
	declared := stored
	if declared == "" {
		return e.ID
	}
	return e.ID + entityPkg.StateRefSeparator + declared
}

// copyOffersFunc lists the copy affordances available from one face, as
// [entitymanager.CopyAffordances.CopiesForSource] does. A named type so the
// wiring site and the affordance service agree on one signature.
type copyOffersFunc func(
	ctx context.Context, entityType, face, sourceID string,
) ([]entitymanager.CopyOffer, error)

// computeCopyOffers lists the copy affordances available from e's stored face.
// It returns nil, so `_copies` is omitted, when the capability is not wired or
// the query fails; a failure is logged. An empty list means the face declares
// no copies. The verdicts come from the kernel's authorization path; this
// service must never compute invocability itself.
func (svc affordanceService) computeCopyOffers(
	ctx context.Context, e *entityPkg.Entity,
) []v1.CopyOffer {
	if svc.copies == nil || e == nil {
		return nil
	}
	offers, err := svc.copies(ctx, e.Type, e.Face.String(), e.ID)
	if err != nil {
		if !errors.Is(ctx.Err(), context.Canceled) {
			slog.Warn("dataentry: computing copy offers failed; _copies omitted",
				"entity", e.ID, "type", e.Type, "err", err)
		}
		return nil
	}
	out := make([]v1.CopyOffer, 0, len(offers))
	for _, o := range offers {
		out = append(out, v1.CopyOffer{
			Name:       o.Name,
			Label:      o.Label,
			TargetFace: o.TargetFace,
			Allowed:    o.Allowed,
			Reason:     o.Reason,
			OnSuccess:  copyOnSuccessWire(o.OnSuccess),
			Checks:     o.Checks,
		})
	}
	return out
}

func computeConversionOffers(ctx context.Context, svc affordanceService, e *entityPkg.Entity) []v1.ConversionOffer {
	if svc.conversions == nil || e == nil {
		return nil
	}
	offers := svc.conversions(ctx, e.Type, e.ID)
	out := make([]v1.ConversionOffer, 0, len(offers))
	for _, o := range offers {
		out = append(out, v1.ConversionOffer{
			Name:          o.Name,
			Label:         o.Label,
			To:            o.To,
			Allowed:       o.Allowed,
			Reason:        o.Reason,
			MappedFields:  o.MappedFields,
			ContentMapped: o.ContentMapped,
			FaceChoices:   o.FaceChoices,
		})
	}
	return out
}

// computeTaskItemOffers lists the task-item recipes whose source is e's type.
// Nil when the capability is not wired or no recipe starts from e's type.
func computeTaskItemOffers(
	ctx context.Context, svc affordanceService, e *entityPkg.Entity,
) []v1.TaskItemConversionOffer {
	if svc.taskItems == nil || e == nil {
		return nil
	}
	offers := svc.taskItems(ctx, e)
	if len(offers) == 0 {
		return nil
	}
	out := make([]v1.TaskItemConversionOffer, 0, len(offers))
	for _, o := range offers {
		out = append(out, v1.TaskItemConversionOffer{
			Name: o.Name, Label: o.Label, To: o.To, Item: o.Item, Allowed: o.Allowed, Reason: o.Reason,
		})
	}
	return out
}

// copyOnSuccessWire projects a copy's declared follow-through onto the wire,
// nil when nothing was declared so an undeclared block is omitted rather than
// sent as an empty object. The landing's default is spelled out as
// `written`, so a client never infers it from an absent field.
func copyOnSuccessWire(s metamodel.CopyOnSuccess) *v1.CopyOnSuccess {
	if s.Message == "" && s.Landing.IsZero() {
		return nil
	}
	l := s.Landing
	landing := v1.CopyLanding{Mode: metamodel.LandingWritten}
	switch {
	case l.Mode != "":
		landing.Mode = l.Mode
	case l.World != "" && l.Face == "":
		landing.Mode = "world"
		landing.World = l.World
	case l.Face != "" && l.World == "":
		landing.Mode = "face"
		landing.Face = l.Face
	}
	return &v1.CopyOnSuccess{Message: s.Message, Landing: landing}
}
