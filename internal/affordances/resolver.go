package affordances

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// FieldVerdicts carries per-entity field-level affordance decisions.
// All maps are sparse: an absent key means the permissive default
// (writable / visible / option allowed). The data-entry adapter maps
// this onto its own wire-shape verdict type.
type FieldVerdicts struct {
	Writable map[string]bool
	Visible  map[string]bool
	Options  map[string]map[string]bool
	// Attribution maps a denied field (or "field=option") to the
	// role/grant that produced the deny, for the audit Summary channel
	// (DR-C5). Sparse — only denies appear; never surfaced on the wire.
	Attribution map[string]string
}

// RelationVerdicts carries per-entity relation-level decisions, sparse
// by relation type.
type RelationVerdicts struct {
	Types map[string]RelationVerdict
}

// RelationVerdict is the decision for one relation type.
type RelationVerdict struct {
	Creatable bool
	Removable bool
	// Fields maps a meta key to whether it is writable. When MetaClosed is
	// false it is sparse: only read-only keys appear and an absent key is
	// writable. When MetaClosed is true it lists every declared meta key and
	// every key a grant names, and an absent key is read-only.
	Fields map[string]bool
	// MetaClosed is true when some role declares meta `fields:` for the
	// relation type and no role on the row lifts the restriction. The grants
	// are then an allowlist, as entity `fields:` grants are (BUG-O8QP7GX).
	MetaClosed bool
	// Attribution maps a denied dimension ("create", "remove",
	// "fields.<name>") to the role/grant that denied it.
	Attribution map[string]string
}

// MetaWritable reports whether v lets the caller write meta key.
func (v RelationVerdict) MetaWritable(key string) bool {
	if writable, ok := v.Fields[key]; ok {
		return writable
	}
	return !v.MetaClosed
}

// PolicyResolver answers field/option/relation affordance queries from
// a compiled acl.yaml policy. Construct with [New]; safe for concurrent
// use.
type PolicyResolver struct {
	policy *acl.Policy
	meta   *metamodel.Metamodel
	lookup RelationLookup

	// declarative sources role attribution via acl.Declarative —
	// groups, containment, and typed-Source attribution. Required
	// (never nil after [New] returns); [New] rejects a nil argument.
	declarative *acl.Declarative

	// machines is the compiled enum state machines (TKT-E4LW2). Used by
	// [PolicyResolver.TransitionVerdicts] to resolve which transitions the
	// current principal can perform on an entity. May be nil / empty (a
	// metamodel with no transitions) — TransitionVerdicts then returns nil.
	machines *transitions.Transitions

	// envs holds the compiled predicate env per entity type, reused
	// across grants of that type.
	envs map[string]*predicate.Env

	// grants is indexed by (role, entityType, face) → compiled grant blocks.
	grants grantIndex

	// typesWithVisible records entity types for which ANY role declares a
	// `visible:` block. Under the historical marker ([WithHistoricalSubject])
	// such a type gets a type-level closed-world so a reader whose live roles
	// were reduced to globals-only (see resolveViaDeclarative) fails closed
	// rather than defaulting to all-visible (TKT-73C6B2).
	typesWithVisible map[string]bool

	// traversals answers `related(...)` in `when:`; nil unless
	// [WithTraversals] is passed to [New].
	traversals TraversalBinder
	// traversalProgs lists, per entity type, every compiled `when:` of any
	// role that uses related(), so one bind answers all of a row's grants.
	traversalProgs map[string][]*predicate.Program
	// countingProgs holds every compiled `when:` that calls has_relation or
	// count_relations, so passes can refuse one on a historical subject
	// with a map lookup. Filled while [New] compiles; read-only afterwards.
	countingProgs map[*predicate.Program]bool

	// flowEdits narrows the writable fields of a row a flow run holds; nil
	// unless [WithFlowEdits] is passed to [New].
	flowEdits FlowEditCeiling
}

// grantKey names the compiled grants of one block key of one role. face is
// empty for a key that names the type alone, which applies on every face of
// the type. A `type@face` key (accepted in `fields:` and `options:` only)
// sets face, and its grants apply on rows of that face only.
type grantKey struct {
	role       string
	entityType string
	face       entity.Face
}

// grantIndex holds the compiled blocks of every role, by block key.
type grantIndex map[grantKey]*compiledGrants

// typeGrants returns the grants role declares under the bare entityType key,
// or nil.
func (g grantIndex) typeGrants(role, entityType string) *compiledGrants {
	return g[grantKey{role: role, entityType: entityType}]
}

// rowGrants returns the grants of role that apply to a row of e's type and
// face: the bare type key, then the key naming e's face. Within one role the
// two are a union, as roles are across the row (BUG-Y5UF3K).
func (g grantIndex) rowGrants(role string, e *entity.Entity) []*compiledGrants {
	out := make([]*compiledGrants, 0, 2)
	if cg := g.typeGrants(role, e.Type); cg != nil {
		out = append(out, cg)
	}
	if e.Face != "" {
		if cg := g[grantKey{role: role, entityType: e.Type, face: e.Face}]; cg != nil {
			out = append(out, cg)
		}
	}
	return out
}

// compiledGrants is the per-(role, type) bundle of compiled grants. A
// nil slice value distinguishes "block declared (opt-in)" from "block
// absent"; the presence flags record which blocks the role declared
// for this type.
type compiledGrants struct {
	fields    []compiledFieldGrant
	visible   []compiledFieldGrant
	options   []compiledOptionGrant
	relations []compiledRelationGrant

	declaredFields    bool
	declaredVisible   bool
	declaredOptions   bool
	declaredRelations bool
}

// New compiles the policy's affordance grants against the metamodel
// and returns a PolicyResolver. Every grant's `when:` predicate is
// compiled up front; all compile errors are collected and joined so an
// operator sees every failure in one pass (DR-S2). All arguments must
// be non-nil.
//
// The policy is read from `declarative.Policy()` — the same object
// the resolver uses for role attribution — so the two cannot drift
// (RR-WTLD). Callers that want an all-permissive resolver wire
// NopFieldVerdictResolver at the dispatch boundary instead.
//
// The full *metamodel.Metamodel is required (not a narrower slice):
// the resolver can be asked about any entity type at runtime, and for
// each it needs that type's property defs (to build the predicate env
// and coerce values) and the relation defs (to validate relation
// grant targets). Narrowing to a per-type view would just move the
// whole-metamodel dependency to the caller.
//
// The lookup argument is consumed by predicate host functions
// (has_relation, count_relations). acl.Graph and
// affordances.RelationLookup overlap on HasEdge but the latter
// carries OutgoingCounts; consolidating them is a follow-up cleanup.
func New(
	meta *metamodel.Metamodel,
	lookup RelationLookup, declarative *acl.Declarative, opts ...Option,
) (*PolicyResolver, error) {
	if meta == nil {
		return nil, errors.New("affordances: New: meta must be non-nil")
	}
	if lookup == nil {
		return nil, errors.New("affordances: New: lookup must be non-nil")
	}
	if declarative == nil {
		return nil, errors.New("affordances: New: declarative must be non-nil")
	}
	policy := declarative.Policy()
	r := &PolicyResolver{
		policy:           policy,
		meta:             meta,
		lookup:           lookup,
		declarative:      declarative,
		envs:             map[string]*predicate.Env{},
		grants:           grantIndex{},
		typesWithVisible: map[string]bool{},
		traversalProgs:   map[string][]*predicate.Program{},
		countingProgs:    map[*predicate.Program]bool{},
	}
	for _, opt := range opts {
		opt(r)
	}
	if policy == nil {
		return r, nil
	}

	var errs []error
	for roleName, role := range policy.Roles {
		errs = append(errs, r.compileRole(roleName, role)...)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return r, nil
}

// WithMachines injects the compiled enum state machines so
// [PolicyResolver.TransitionVerdicts] can resolve performable transitions.
// Optional and chainable: a resolver without machines (or with an empty set)
// answers TransitionVerdicts with nil, so existing callers that don't wire
// transitions are unaffected.
//
// CONCURRENCY: this is the one mutator on an otherwise-immutable-after-[New]
// resolver, so the "safe for concurrent use" guarantee holds only if it is
// called during single-threaded wiring, BEFORE the resolver is shared — which
// is the sole production call site (ResolverFromProfile, synchronous, before
// the resolver escapes). It is a setter rather than a [New] parameter
// deliberately: machines are optional and adding a required arg would churn all
// [New] callers. Never call WithMachines concurrently with TransitionVerdicts.
func (r *PolicyResolver) WithMachines(m *transitions.Transitions) *PolicyResolver {
	r.machines = m
	// A transition verdict is served to principals (`_transitions`) and its
	// when: reads the raw graph, so it carries the same bit an ACL grant does.
	for _, entityType := range r.meta.EntityTypes() {
		for _, prop := range m.MachineProps(entityType) {
			for edge, prog := range m.TraversingWhens(entityType, prop) {
				warnConditionallyVisible(r.meta, r.policy, entityType,
					fmt.Sprintf("transition %s.%s %s when:", entityType, prop, edge), prog)
			}
		}
	}
	return r
}

// EntryValues returns, for each state-machine-typed property of entityType, the
// value a create must enter at (the machine's Initial, else Default — BUG-X1C7S)
// (TKT-3G93B8). A create form uses it to lock a machine field to its initial
// value: the field is not freely editable on create. Returns an empty map when
// no machines are wired or entityType has no machine-typed property.
func (r *PolicyResolver) EntryValues(entityType string) map[string]string {
	out := map[string]string{}
	if r.machines == nil || r.machines.Empty() {
		return out
	}
	for _, prop := range r.machines.MachineProps(entityType) {
		if entry := r.machines.EntryValue(entityType, prop); entry != "" {
			out[prop] = entry
		}
	}
	return out
}

// env returns (compiling on first use) the predicate env for an entity
// type. Envs are cached so every grant of a type shares one.
func (r *PolicyResolver) env(entityType string) (*predicate.Env, error) {
	if e, ok := r.envs[entityType]; ok {
		return e, nil
	}
	e, err := buildEnv(r.meta, entityType)
	if err != nil {
		// coverage-ignore: defensive: buildEnv only errors from DeclareVar/DeclareFunc on constant non-empty names into
		// a fresh env, which
		// cannot fail; no input reaches this branch
		return nil, err
	}
	r.envs[entityType] = e
	return e, nil
}

// compileRole compiles every grant block of one role across all the
// entity types it mentions, recording per-(role, type) compiled
// grants. Returns the collected compile errors (path-prefixed).
func (r *PolicyResolver) compileRole(roleName string, role acl.RoleDef) []error {
	var errs []error
	get := func(k grantKey) *compiledGrants {
		g := r.grants[k]
		if g == nil {
			g = &compiledGrants{}
			r.grants[k] = g
		}
		return g
	}

	for key, grants := range role.Fields {
		bk, err := r.parseBlockKey(roleName, blockFields, key, true)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		g := get(bk.grantKey(roleName))
		g.declaredFields = true
		errs = append(errs, r.compileFieldBlock(roleName, bk, blockFields, grants, &g.fields)...)
	}
	for key, grants := range role.Visible {
		bk, err := r.parseBlockKey(roleName, blockVisible, key, false)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		g := get(bk.grantKey(roleName))
		g.declaredVisible = true
		r.typesWithVisible[bk.entityType] = true
		errs = append(errs, r.compileFieldBlock(roleName, bk, blockVisible, grants, &g.visible)...)
	}
	for key, grants := range role.Options {
		bk, err := r.parseBlockKey(roleName, "options", key, true)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		g := get(bk.grantKey(roleName))
		g.declaredOptions = true
		errs = append(errs, r.compileOptionBlock(roleName, bk, grants, &g.options)...)
	}
	for key, grants := range role.Relations {
		bk, err := r.parseBlockKey(roleName, "relations", key, false)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		g := get(bk.grantKey(roleName))
		g.declaredRelations = true
		for i, rg := range grants {
			errs = append(errs, r.compileRelationGrant(g, roleName, bk.entityType, i, rg)...)
		}
	}
	return errs
}

// compileFieldBlock validates + compiles a fields/visible block,
// appending compiled grants to out. block is the YAML key for error
// paths ("fields" or "visible").
func (r *PolicyResolver) compileFieldBlock(
	roleName string, bk blockKey, block string, grants []acl.FieldGrant, out *[]compiledFieldGrant,
) []error {
	var errs []error
	entityType := bk.entityType
	for i, fg := range grants {
		if verr := r.validateField(roleName, bk, block, i, fg.Field); verr != nil {
			errs = append(errs, verr)
			continue
		}
		if block == blockVisible {
			if err := refuseRollupRead(r.meta, roleName, entityType, i, fg.Field, fg.When); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		prog, err := r.compile(roleName, bk.key, entityType, block, i, fg.When)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if block == blockVisible {
			if err := requireLowerable(r.meta, roleName, entityType, i, fg.Field, prog); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		*out = append(*out, compiledFieldGrant{field: fg.Field, program: prog})
	}
	return errs
}

func (r *PolicyResolver) compileOptionBlock(
	roleName string, bk blockKey, grants []acl.OptionGrant, out *[]compiledOptionGrant,
) []error {
	var errs []error
	for i, og := range grants {
		if verr := r.validateOption(roleName, bk, i, og.Field, og.Option); verr != nil {
			errs = append(errs, verr)
			continue
		}
		prog, err := r.compile(roleName, bk.key, bk.entityType, "options", i, og.When)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		*out = append(*out, compiledOptionGrant{field: og.Field, option: og.Option, program: prog})
	}
	return errs
}

func (r *PolicyResolver) compileRelationGrant(
	g *compiledGrants, roleName, entityType string, i int, rg acl.RelationGrant,
) []error {
	var errs []error
	if verr := r.validateRelation(roleName, entityType, i, rg.Relation); verr != nil {
		// Unknown relation type: report and skip the whole grant —
		// none of its dimensions can meaningfully gate anything.
		return append(errs, verr)
	}
	prog, err := r.compile(roleName, entityType, entityType, "relations", i, rg.When)
	if err != nil {
		errs = append(errs, err)
	}
	cr := compiledRelationGrant{
		relation: rg.Relation,
		create:   rg.Create,
		remove:   rg.Remove,
		program:  prog,
	}
	metaFailed := false
	for j, fg := range rg.Fields {
		fprog, ferr := r.compile(roleName, entityType, entityType,
			fmt.Sprintf("relations[%d].fields", i), j, fg.When)
		if ferr != nil {
			errs = append(errs, ferr)
			metaFailed = true
			continue
		}
		cr.fields = append(cr.fields, compiledFieldGrant{field: fg.Field, program: fprog})
	}
	for j, fg := range rg.Visible {
		fprog, ferr := r.compile(roleName, entityType, entityType,
			fmt.Sprintf("relations[%d].visible", i), j, fg.When)
		if ferr != nil {
			errs = append(errs, ferr)
			metaFailed = true
			continue
		}
		cr.visible = append(cr.visible, compiledFieldGrant{field: fg.Field, program: fprog})
	}
	// Append the grant only when it compiled cleanly end-to-end. A
	// grant that lost a meta field to a compile error must not be
	// half-installed (S4): silently dropping the field would flip a
	// closed-world meta deny into permissive if New ever relaxed to
	// warn-and-continue. New currently hard-fails on any collected
	// error, so this is belt-and-suspenders.
	if err == nil && !metaFailed {
		g.relations = append(g.relations, cr)
	}
	return errs
}

// compile compiles one grant predicate against entityType's env. key is the
// block key as written, for error paths. An empty `when` yields a nil
// program, which the evaluator (passes) treats as an unconditional
// grant — nil is the intended sentinel here, not an error-absent
// invalid value.
//
//nolint:nilnil // nil program is the documented "unconditional" sentinel
func (r *PolicyResolver) compile(
	roleName, key, entityType, block string, idx int, when string,
) (*predicate.Program, error) {
	if when == "" {
		return nil, nil
	}
	env, err := r.env(entityType)
	if err != nil {
		// coverage-ignore: defensive: r.env only errors when buildEnv errors, which cannot happen (constant env
		// declarations); unreachable
		return nil, fmt.Errorf("roles.%s.%s.%s[%d]: %w", roleName, block, key, idx, err)
	}
	prog, err := predicate.Compile(env, when)
	if err == nil && len(prog.Traversals()) > 0 {
		err = predicatefns.ValidateTraversals(r.meta, entityType, prog)
		if err == nil {
			err = refuseIdentityTraversal(prog)
		}
		if err == nil {
			err = refuseUnionTraversal(r.meta, entityType, prog)
		}
		if err == nil && r.traversals == nil {
			err = fmt.Errorf("%s(...) is not available: no store is wired to answer it", predicate.FuncRelated)
		}
		if err == nil {
			r.traversalProgs[entityType] = append(r.traversalProgs[entityType], prog)
			warnConditionallyVisible(r.meta, r.policy, entityType,
				fmt.Sprintf("acl.yaml roles.%s.%s.%s[%d]", roleName, block, key, idx), prog)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("roles.%s.%s.%s[%d].when: %w", roleName, block, key, idx, err)
	}
	if countsEdges(prog) {
		r.countingProgs[prog] = true
	}
	return prog, nil
}

// FieldVerdicts computes the sparse field-level verdicts for e against
// the principal carried on ctx, for reading e and for updating it.
//
// Every role that applies to e contributes a set per dimension, and a field
// or option is allowed when any contribution holds it (BUG-Y5UF3K). A role
// with a block for e's type contributes what the block grants on e. A role
// without one contributes every declared field (or option) when it holds the
// dimension's verb on e's type and face: read for visibility, update for
// writability and options. The client ceiling then removes fields.
func (r *PolicyResolver) FieldVerdicts(ctx context.Context, e *entity.Entity) FieldVerdicts {
	return r.fieldVerdicts(ctx, e, acl.VerbUpdate)
}

// CreateFieldVerdicts is [PolicyResolver.FieldVerdicts] for creating e: a role
// without a `fields:` or `options:` block qualifies by holding create on e's
// type and face rather than update. A create gate asks this, so a role that may
// create a type and writes every field of it on create keeps doing so when the
// principal also holds a role with a `fields:` block. Asking update here would
// narrow it; asking "create or update" in FieldVerdicts instead would let a
// create-only role open every field on an update the other role authorizes.
func (r *PolicyResolver) CreateFieldVerdicts(ctx context.Context, e *entity.Entity) FieldVerdicts {
	return r.fieldVerdicts(ctx, e, acl.VerbCreate)
}

// rowRolesFor reads which conditional `read:`, `update:` and `delete:`
// entries of the roles hold on e (TKT-3X3P163). A row that is not stored yet,
// and an offline analysis ([WithStaticGrants]), count every condition as met.
// A past version counts none: its own values would be judged under today's
// policy.
func rowRolesFor(ctx context.Context, req *acl.Request, e *entity.Entity, create bool) acl.RowRoles {
	switch {
	case create || e.ID == "" || isStaticGrants(ctx):
		return acl.RolesOnNewRow(req, e.Type)
	case IsHistoricalSubject(ctx):
		return acl.RolesOnUnknownRow(req, e.Type)
	default:
		return acl.RolesOnRow(ctx, req, e.Type, e.ID)
	}
}

// fieldVerdicts computes the field verdicts for e. writeVerb is the verb a
// role without a `fields:` or `options:` block must hold to contribute every
// field or option: update for an existing row, create for a new one.
func (r *PolicyResolver) fieldVerdicts(ctx context.Context, e *entity.Entity, writeVerb acl.Verb) FieldVerdicts {
	out := FieldVerdicts{}
	if e == nil || r.policy == nil {
		return out
	}

	writable := newDimension()
	visible := newDimension()
	options := newOptionDimension()

	// Historical type-level closed-world (TKT-73C6B2): when serializing a
	// snapshot of a type that ANY role gates with `visible:`, force the visible
	// dimension to opt in up front. Ordinarily the `visible:` closed-world is
	// role-scoped: it bites only for roles the reader holds that declare a
	// block, so a reader with no such role sees all fields and is protected only
	// by the row-level read gate. For history that is not enough: the reader's
	// live roles are reduced to globals-only (resolveViaDeclarative), which can
	// drop the very role that declared the block, and the reduced set would
	// otherwise default to all-visible, leaking a field that was redacted at
	// write time. Opting in here means every field not affirmatively granted
	// visible by a globally-held role is hidden.
	//
	// A global role that declares no `visible:` block but reads the snapshot's
	// type and face is such an affirmative grant, of every field (BUG-Y5UF3K).
	// It is how that role answers on every live read, and it depends only on
	// the reader's assignments, never on the subject's live graph. History
	// roles are a subset of live roles and the union only grows with roles, so
	// history stays no wider than a live read by the same reader. Still
	// stricter than live; a holder of acl.PermHistoryReadRedacted bypasses
	// redaction entirely at the handler.
	if IsHistoricalSubject(ctx) && r.typesWithVisible[e.Type] {
		visible.optIn(kindHidden)
	}

	req, err := r.requestFor(ctx)
	if err != nil {
		return r.denyAllFields(e.Type, writeVerb)
	}
	fieldUniverse := r.declaredFields(e.Type)
	writeUniverse := writeUniverseFor(fieldUniverse, writeVerb)
	enumValues := r.enumOptions(e.Type)

	bc, roles := r.bindingFor(ctx, req, e, rowRolesFor(ctx, req, e, writeVerb == acl.VerbCreate))
	if bc != nil {
		var blockless blocklessRoles
		for _, role := range roles {
			blockless.add(role, r.applyRoleBlocks(ctx, bc, role, writeVerb, writable, visible, options))
		}
		blockless.contribute(bc, writeVerb, fieldUniverse, writeUniverse, enumValues, writable, visible, options)
	}

	// Client attenuation, field axis (TKT-IAC8TX). Applied AFTER every role
	// grant because a ceiling only ever removes: whatever the roles allowed,
	// this can subtract from, and nothing here can add. Applied BEFORE the
	// universe is resolved so a `visible:` ceiling gets the same closed-world
	// treatment a role-declared block does, which is what makes a property
	// added to the metamodel later hidden from a restricted client by default.
	r.applyClientCeiling(req, e.Type, visible)

	// Flow edit ceiling, writable axis (TKT-XI7IDBS). Also after the role
	// union and only removing. Update of a live row only: a create has no
	// run, and a snapshot is never written.
	if writeVerb == acl.VerbUpdate && !IsHistoricalSubject(ctx) {
		applyFlowEdits(ctx, r.flowEdits, req, e, fieldUniverse, writeUniverse, writable)
	}

	out.Writable, out.Attribution = writable.deny(writeUniverse, out.Attribution)
	if writeVerb != acl.VerbUpdate {
		delete(out.Writable, acl.ContentField)
		delete(out.Attribution, acl.ContentField)
	}
	out.Visible, out.Attribution = visible.deny(fieldUniverse, out.Attribution)
	hideUnreadableRowRefs(ctx, r.meta, req, e, &out)
	out.Options, out.Attribution = options.deny(enumValues, out.Attribution)
	return out
}

// writeUniverseFor returns the names a `fields:` block denies from when it
// does not grant them. On an update that is the declared properties and the
// body ([acl.ContentField]); a create does not judge the body, so it is the
// declared properties alone.
func writeUniverseFor(fieldUniverse []string, writeVerb acl.Verb) []string {
	if writeVerb != acl.VerbUpdate {
		return fieldUniverse
	}
	return append(slices.Clip(fieldUniverse), acl.ContentField)
}

// blocklessRoles lists, per dimension, the roles on a row that declare no
// block for the row's type in that dimension.
type blocklessRoles struct {
	fields, visible, options []string
}

// add records role under every dimension declared reports false for.
func (b *blocklessRoles) add(role string, declared declaredBlocks) {
	if !declared.fields {
		b.fields = append(b.fields, role)
	}
	if !declared.visible {
		b.visible = append(b.visible, role)
	}
	if !declared.options {
		b.options = append(b.options, role)
	}
}

// contribute adds what each block-less role gives: every field (or option)
// of a dimension whose verb the role holds on the row. Only a dimension some
// block closed on this row is visited: elsewhere nothing is denied and the
// contribution would change nothing, so the verb is not asked.
func (b *blocklessRoles) contribute(
	bc *bindingContext, writeVerb acl.Verb, fieldUniverse, writeUniverse []string, enumValues map[string][]string,
	writable, visible *dimension, options *optionDimension,
) {
	holdsWrite := bc.verbMemo(writeVerb)
	if writable.optedIn && slices.ContainsFunc(b.fields, holdsWrite) {
		writable.allowAll(writeUniverse)
	}
	holdsRead := func(role string) bool { return bc.roleHoldsVerb(role, acl.VerbRead) }
	if visible.optedIn && slices.ContainsFunc(b.visible, holdsRead) {
		visible.allowAll(fieldUniverse)
	}
	if len(options.optedInFields) > 0 && slices.ContainsFunc(b.options, holdsWrite) {
		options.allowAll(enumValues)
	}
}

// declaredBlocks reports which field blocks a role declares for a type.
type declaredBlocks struct {
	fields, visible, options bool
}

// applyRoleBlocks folds the blocks role declares for the row's type and face
// into the dimensions and reports which it declared. A role with a block
// contributes what the block grants on the row; what a role without one
// contributes is decided after every role is folded (see fieldVerdicts). A
// `type@face` block counts on rows of its face only, beside the bare type
// block (see grantIndex.rowGrants).
//
// Where the role's own `read:` or `update:` condition withholds it, its
// block still closes the dimension and grants nothing (TKT-3X3P163).
func (r *PolicyResolver) applyRoleBlocks(
	ctx context.Context, bc *bindingContext, role string, writeVerb acl.Verb,
	writable, visible *dimension, options *optionDimension,
) declaredBlocks {
	var declared declaredBlocks
	writes := bc.evaluatorFor(role, writeVerb)
	reads := bc.evaluatorFor(role, acl.VerbRead)
	for _, g := range r.grants.rowGrants(role, bc.entity) {
		if g.declaredFields {
			r.applyFieldGrants(ctx, writes, role, "read-only", g.fields, writable)
			declared.fields = true
		}
		if g.declaredVisible {
			r.applyFieldGrants(ctx, reads, role, kindHidden, g.visible, visible)
			declared.visible = true
		}
		if g.declaredOptions {
			r.applyOptionGrants(ctx, writes, role, g.options, options)
			declared.options = true
		}
	}
	return declared
}

// declaredFields returns the metamodel-declared property names for an
// entity type — the closed-world universe a fields/visible block
// denies from. Unknown type yields an empty set.
func (r *PolicyResolver) declaredFields(entityType string) []string {
	def, ok := r.meta.Entities[entityType]
	if !ok {
		return nil
	}
	out := make([]string, 0, len(def.Properties))
	for name := range def.Properties {
		out = append(out, name)
	}
	return out
}

// enumOptions returns, per enum-typed field, its declared option
// values — the closed-world universe an options block denies from.
func (r *PolicyResolver) enumOptions(entityType string) map[string][]string {
	def, ok := r.meta.Entities[entityType]
	if !ok {
		return nil
	}
	out := map[string][]string{}
	for name, prop := range def.Properties {
		values := prop.Values
		if len(values) == 0 {
			if ct, ok := r.meta.Types[prop.Type]; ok {
				values = ct.Values
			}
		}
		if len(values) > 0 {
			out[name] = values
		}
	}
	return out
}

// RelationVerdicts computes the sparse relation-level verdicts for e.
func (r *PolicyResolver) RelationVerdicts(ctx context.Context, e *entity.Entity) RelationVerdicts {
	return r.relationVerdicts(ctx, e, true)
}

// UnconditionalRelationVerdicts is [PolicyResolver.RelationVerdicts] with
// every `when:` treated as false. A grant then allows only if it has no
// `when:`. The roles are resolved for e's id, which every face of the entity
// shares. The answer is therefore a lower bound for every face of e, and
// depends on the policy and the id only, never on a row's content.
//
// A write gate uses it for a face of e the caller cannot read. Evaluating
// that face's `when:` would make the verdict depend on a row the caller
// cannot see; skipping the face would let a `when:` that denies on it pass.
func (r *PolicyResolver) UnconditionalRelationVerdicts(ctx context.Context, e *entity.Entity) RelationVerdicts {
	return r.relationVerdicts(ctx, e, false)
}

// relationVerdicts computes the relation verdicts for e. conditional
// evaluates each `when:`; otherwise a `when:` fails.
func (r *PolicyResolver) relationVerdicts(ctx context.Context, e *entity.Entity, conditional bool) RelationVerdicts {
	out := RelationVerdicts{}
	if e == nil || r.policy == nil {
		return out
	}
	req, err := r.requestFor(ctx)
	if err != nil {
		return r.denyAllRelations()
	}
	rows := acl.RolesOnUnknownRow(req, e.Type)
	if conditional {
		rows = rowRolesFor(ctx, req, e, false)
	}
	bc, roles := r.bindingFor(ctx, req, e, rows)
	if bc == nil {
		return out
	}

	acc := newRelationAccumulator()
	verbHeld := relationVerbHolder(r.meta, bc, conditional)
	lifts := relationLifts{
		global: bc.globalRoles, listed: map[string]map[string]bool{}, metaOpen: map[roleRelation]bool{},
	}
	for _, role := range roles {
		g := r.grants.typeGrants(role, e.Type)
		if g == nil || !g.declaredRelations {
			continue
		}
		listed := map[string]bool{}
		on := bc.evaluatorFor(role, acl.VerbUpdate)
		for _, rg := range g.relations {
			listed[rg.relation] = true
			holds := rg.program == nil
			if conditional {
				holds = r.passes(ctx, bc, rg.program, role)
			}
			eligible := holds && bc.globalRoles[role]
			createPassed := eligible && verbHeld(role, rg.relation, acl.VerbCreate)
			grantPassed := eligible && verbHeld(role, rg.relation, acl.VerbUpdate)
			removePassed := eligible && verbHeld(role, rg.relation, acl.VerbDelete)
			metaPassed := unconditionalMetaResults(rg, grantPassed)
			if conditional {
				metaPassed = r.metaFieldResults(ctx, on, role, rg, grantPassed)
			}
			if grantPassed && len(rg.fields) == 0 {
				lifts.metaOpen[roleRelation{role, rg.relation}] = true
			}
			acc.observe(role, rg, createPassed, removePassed, metaPassed)
		}
		lifts.listed[role] = listed
	}
	lifts.apply(acc, verbHeld)
	out.Types = acc.verdicts(func(rt string) ([]string, []string) { return relationMetaFields(r.meta, rt) })
	return out
}

// relationMetaFields returns the meta properties relType declares and the
// order properties the engine manages for it. The properties are the
// closed-world universe a meta `fields:` block denies from, as the declared
// properties are for an entity type. The order properties are positions, not
// content: they stay writable unless a grant names them. A plain function:
// PolicyResolver is at its method cap.
func relationMetaFields(meta *metamodel.Metamodel, relType string) (props, order []string) {
	def, ok := meta.Relations[relType]
	if !ok {
		return nil, nil
	}
	props = make([]string, 0, len(def.Properties))
	for name := range def.Properties {
		props = append(props, name)
	}
	for _, name := range []string{def.OutgoingOrderProperty(), def.IncomingOrderProperty()} {
		if name != "" {
			order = append(order, name)
		}
	}
	return props, order
}

// RelationFieldVerdicts computes the sparse per-meta-field READ-visibility
// verdict for one relation edge: relType links FROM the entity `from`, and
// metaKeys are the property names actually present on the edge about to be
// serialized. The result is a sparse map keyed by meta field name; an absent
// key means visible (the permissive default), a `false` value means hidden.
// This is the relation-side analog of [PolicyResolver.FieldVerdicts]'s Visible
// dimension, resolved against the SAME bindings so has_relation / count_relations
// / has_role behave identically (TKT-B1F5Q1).
//
// Role grants are keyed by the FROM entity type (the source owns the relation
// grant block, matching [PolicyResolver.RelationVerdicts]). A relation
// `visible:` field is visible only when BOTH the whole relation grant's `when:`
// AND the field's own `when:` pass — a field can be more restrictive than its
// grant, never less (same rule as write-side metaFieldResults).
//
// The deny universe is metaKeys (the edge's actual property names) plus any
// grant-mentioned candidate — so redaction covers exactly what would otherwise
// reach the wire, including free-form meta keys not declared in the metamodel.
//
// This is always resolved against a LIVE source entity: the live relation GET,
// and relation history's live-source case (a deleted-source relation history
// serves no meta at all, so it never reaches here — IB-review #1). There is
// therefore no historical-subject / fail-closed-reconstruct handling on this
// path; redaction is simply "today's policy against the live source."
func (r *PolicyResolver) RelationFieldVerdicts(
	ctx context.Context, from *entity.Entity, relType string, metaKeys []string,
) map[string]bool {
	if from == nil || r.policy == nil {
		return nil
	}

	visible := newDimension()
	req, err := r.requestFor(ctx)
	if err != nil {
		// No identity: hide every meta value on the edge.
		visible.optIn(kindHidden)
		denied, _ := visible.deny(metaKeys, nil)
		return denied
	}
	bc, roles := r.bindingFor(ctx, req, from, rowRolesFor(ctx, req, from, false))
	if bc != nil {
		var blockless []string
		for _, role := range roles {
			if !r.applyRelationVisible(ctx, bc, role, relType, visible) {
				blockless = append(blockless, role)
			}
		}
		// Role union (BUG-Y5UF3K), as in FieldVerdicts: a role that declares
		// no meta `visible:` list for relType shows every meta key on the edge
		// when it reads the source's type and face, so holding it never hides
		// a key another role restricts.
		if visible.optedIn {
			for _, role := range blockless {
				if bc.roleHoldsVerb(role, acl.VerbRead) {
					visible.allowAll(metaKeys)
				}
			}
		}
	}

	denied, _ := visible.deny(metaKeys, nil)
	return denied
}

// RelationMetaGated reports whether any role of r's policy, on any source
// type, declares meta `visible:` grants for relType, so that
// [PolicyResolver.RelationFieldVerdicts] can hide a meta key of some relation
// of that type from some reader. False means no reader is ever denied a meta
// key of relType (apart from a request with no identity, which callers refuse
// before they get here).
//
// It is a fact about the policy, not about a principal: the answer is the
// same for every request. It is a function, not a method, because
// PolicyResolver is at its method cap.
func RelationMetaGated(r *PolicyResolver, relType string) bool {
	for _, g := range r.grants {
		for _, rg := range g.relations {
			if rg.relation == relType && len(rg.visible) > 0 {
				return true
			}
		}
	}
	return false
}

// RelationMetaRestricted reports whether the request bound to ctx can be
// denied any meta key of a relType edge whose source is from, including a key
// the edge does not carry now. [PolicyResolver.RelationFieldVerdicts] judges
// only the keys it is given, so it cannot tell "every present key is visible"
// from "nothing on this edge can be hidden". A last-updated time served next
// to a restricted edge would say when a hidden key was set or cleared.
//
// A request with no identity is restricted. A role that holds read on the
// source and declares no meta `visible:` list for relType lifts every
// restriction (the role union, BUG-Y5UF3K). It is a function, not a method,
// because PolicyResolver is at its method cap.
func RelationMetaRestricted(ctx context.Context, r *PolicyResolver, from *entity.Entity, relType string) bool {
	if from == nil || r.policy == nil {
		return false
	}
	req, err := r.requestFor(ctx)
	if err != nil {
		return true
	}
	if !RelationMetaGated(r, relType) {
		return false // no role restricts it, so skip binding the row
	}
	bc, roles := r.bindingFor(ctx, req, from, rowRolesFor(ctx, req, from, false))
	if bc == nil {
		return false
	}
	visible := newDimension()
	for _, role := range roles {
		if !r.applyRelationVisible(ctx, bc, role, relType, visible) && bc.roleHoldsVerb(role, acl.VerbRead) {
			return false
		}
	}
	return visible.optedIn
}

// applyRelationVisible folds role's meta `visible:` grants for relType into
// visible and reports whether the role declares any. A meta key is allowed
// when both the relation grant's `when:` and the key's own `when:` pass.
func (r *PolicyResolver) applyRelationVisible(
	ctx context.Context, bc *bindingContext, role, relType string, visible *dimension,
) bool {
	g := r.grants.typeGrants(role, bc.entity.Type)
	if g == nil || !g.declaredRelations {
		return false
	}
	declared := false
	for _, rg := range g.relations {
		if rg.relation != relType || len(rg.visible) == 0 {
			continue
		}
		declared = true
		visible.optIn(kindHidden)
		on := bc.evaluatorFor(role, acl.VerbRead)
		grantPassed := r.passes(ctx, on, rg.program, role)
		for _, fg := range rg.visible {
			if grantPassed && r.passes(ctx, on, fg.program, role) {
				visible.allow(fg.field)
			} else {
				visible.observeDeny(fg.field, role)
			}
		}
	}
	return declared
}

// TransitionVerdicts resolves, per state-machine-typed property on e, the
// transitions the ctx principal can perform right now — guard held
// (subject-aware) AND `when:` precondition met — plus, for blocked edges, which
// gate blocked them (TKT-FT8J9). It is the read-side counterpart of the write
// path's transition enforcement, sharing the same evaluation via
// [transitions.Transitions.Performable], so the "what can I do" answer here cannot
// disagree with what a write would accept.
//
// Returns an empty map when no machines are wired, e is nil, or e's type has no
// state-machine property. A list path calls it per row only on a ctx from
// [PrimeTransitions], so the page costs no query per row.
func (r *PolicyResolver) TransitionVerdicts(
	ctx context.Context, e *entity.Entity,
) map[string][]transitions.TransitionVerdict {
	out := map[string][]transitions.TransitionVerdict{}
	if e == nil || r.machines == nil || r.machines.Empty() {
		return out
	}
	guard := r.transitionGuard(ctx)
	for _, prop := range r.machines.MachineProps(e.Type) {
		// Emit an entry for EVERY machine-typed property, even when there are no
		// performable out-edges (a terminal state, or all edges gated). The
		// presence of the key is how a consumer distinguishes "this field is a
		// state machine (render the status control, possibly empty)" from "not a
		// machine field (render the ordinary enum widget)". Dropping terminal
		// fields would make a done ticket's status fall back to a full enum
		// select that offers illegal moves — see TKT-3G93B8. A nil slice from
		// Performable normalizes to an empty (non-nil) slice so it serializes as
		// [] rather than null.
		vs := r.machines.Performable(ctx, e, prop, guard, r.lookup)
		if vs == nil {
			vs = []transitions.TransitionVerdict{}
		}
		out[prop] = vs
	}
	return out
}

// PrimeTransitions answers the graph reads of every transition `when:` on the
// rows' types for a whole page, so [PolicyResolver.TransitionVerdicts] on the
// returned ctx makes no store query per row. Without machines it returns ctx
// unchanged.
//
// A function rather than a method: [PolicyResolver] is at its plimsoll
// method load line.
func PrimeTransitions(ctx context.Context, r *PolicyResolver, rows []*entity.Entity) context.Context {
	if r.machines == nil {
		return ctx
	}
	return r.machines.PrimeTraversals(ctx, rows, r.lookup)
}

// transitionGuard adapts the resolver's ACL into the subject-aware
// [transitions.PermissionGuard] the transition resolver needs, bound to the ctx
// principal. It evaluates with the per-operation [acl.Request] the request edge
// attached to ctx; with none attached the guard holds no permission. Answers
// via [acl.Request.HoldsPermissionForEntity] so ownership-relation-conferred
// permissions are honored (the same subject-aware resolution the write-path
// guard uses).
//
// This guard fails CLOSED unconditionally: a ctx without a resolved identity
// holds no permission, so guarded transitions read as not-performable. Unlike
// the write-path guard (appbuild.transitionGuard), it has NO "no policy → inert
// allow" tier — because it is only ever wired under an active policy
// (ResolverFromProfile constructs the machine-backed resolver only when the
// policy declares affordance grants). Do NOT wire TransitionVerdicts from a
// no-policy/CLI path expecting inert behavior: there, an unstamped principal
// would be shown zero performable transitions even where a write would succeed
// inert. If such a caller is ever needed, add the policy-active tier here first.
func (r *PolicyResolver) transitionGuard(ctx context.Context) transitions.PermissionGuard {
	req, err := r.requestFor(ctx)
	if err != nil {
		return requestGuard{} // no resolved identity → holds no guarded permission
	}
	return requestGuard{req: req}
}

// requestGuard evaluates a transition guard against an acl.Request. A nil
// request (unresolved/unstamped principal) holds no permission → guarded edges
// resolve as not-performable (fail closed). See PolicyResolver.transitionGuard
// for why there is no inert tier.
type requestGuard struct{ req *acl.Request }

func (g requestGuard) HoldsPermission(ctx context.Context, subjectID, permission string) bool {
	if g.req == nil {
		return false
	}
	return g.req.HoldsPermissionForEntity(ctx, subjectID, permission)
}

// bindingFor resolves the effective role set for (principal, entity)
// and builds the binding context shared across grant evaluations for
// this call. Returns nil bc when no policy roles apply.
//
// rows answers the verbs of the roles on e, conditional entries included.
//
// Role resolution flows through the operation's [acl.Request]
// (Request.Globals / Request.ForEntity), which carries group expansion
// and adds containment inheritance.
func (r *PolicyResolver) bindingFor(
	ctx context.Context, req *acl.Request, e *entity.Entity, rows acl.RowRoles,
) (bc *bindingContext, roles []string) {
	p := principal.From(ctx)
	global, roles := r.resolveViaDeclarative(ctx, req, e)
	if len(roles) == 0 {
		return nil, nil
	}
	entityRoles := make(map[string]bool, len(roles))
	for _, r := range roles {
		entityRoles[r] = true
	}
	bc = &bindingContext{
		principal:   p,
		entity:      e,
		entityRoles: entityRoles,
		globalRoles: global,
		lookup:      r.lookup,
		userID:      p.User,
		resolver:    r,
		rows:        rows,
	}
	bc.userFuncs = predicatefns.CurrentUserBindings(bc.identity())
	return bc, roles
}

// applyClientCeiling subtracts the request's client-attenuation field ceiling
// (TKT-IAC8TX) from the visible dimension.
//
// It runs after every role grant and can only REMOVE — a ceiling never grants,
// so a field no role made visible cannot become visible here.
//
// The two spellings map onto the dimension's existing vocabulary rather than a
// parallel mechanism:
//
//   - `visible:` opts the dimension into CLOSED WORLD and allows exactly the
//     named fields, so everything else on the type — including a property added
//     to the metamodel tomorrow — is hidden. Same machinery, same semantics as
//     a role-declared `visible:` block.
//   - `redact:` denies the named fields only, leaving the rest alone.
//
// A denial attributed to the ceiling names the baseline rather than a role, so
// an operator debugging a hidden field can tell "no role grants this" apart
// from "this client is attenuated".
func (r *PolicyResolver) applyClientCeiling(req *acl.Request, entityType string, visible *dimension) {
	// req is the same Request the roles were resolved from, so the roles and
	// the ceiling cannot come from different scopes. FieldVerdicts fails
	// closed before reaching here when no Request is attached.
	fc := req.FieldCeilingFor(entityType)
	if !fc.Constrains() {
		return
	}
	rule := "client-ceiling:" + fc.Baseline
	universe := r.declaredFields(entityType)

	if fc.Visible != nil {
		// Closed world. restrictTo INTERSECTS rather than unions — a field some
		// role already denied stays denied even though the ceiling names it,
		// because a ceiling may only remove.
		visible.restrictTo(fc.Visible, universe, rule)
		return
	}
	visible.redact(fc.Redact, universe, rule)
}

// resolveViaDeclarative resolves the effective role set for
// (principal, entity) from the operation's [acl.Request]: its global
// roles plus, for a live subject, the local and inherited roles
// reachable from the entity.
func (r *PolicyResolver) resolveViaDeclarative(
	ctx context.Context, req *acl.Request, e *entity.Entity,
) (global map[string]bool, roles []string) {
	global = map[string]bool{}
	gr := req.Globals()
	for _, a := range gr.Attributions {
		global[a.Role] = true
	}
	// For a HISTORICAL subject ([WithHistoricalSubject]) the effective role set
	// is GLOBALS-ONLY: local roles (conferred by live `role_relations` edges)
	// and ancestor-conferred roles (via `inherit_roles_through` containment) are
	// resolved by ForEntity against the LIVE graph, which no longer describes
	// the entity as-of-version. Trusting them would let a role newly conferred
	// after capture flip a `visible:` grant OPEN in an old snapshot — both by
	// SELECTING which roles' grant blocks apply and by feeding has_role. Globals
	// are assignment-based (reader-side), so they are the safe tier. Dropping to
	// globals-only can leave a reader with FEWER roles than live; the type-level
	// historical closed-world in [PolicyResolver.FieldVerdicts] compensates so
	// the reduced role set fails closed rather than defaulting to all-visible
	// (TKT-73C6B2 / RR — the role-resolution leak).
	var attrs []acl.RoleAttribution
	if IsHistoricalSubject(ctx) {
		attrs = gr.Attributions
	} else {
		attrs = req.ForEntity(ctx, e.Type, e.ID)
	}
	seen := make(map[string]bool, len(attrs))
	roles = make([]string, 0, len(attrs))
	for _, a := range attrs {
		if seen[a.Role] {
			continue
		}
		seen[a.Role] = true
		roles = append(roles, a.Role)
	}
	// Stable order so multi-role deny attribution is deterministic
	// (RR-QV18 / DR-S3). Matches the legacy effectiveRoles ordering
	// the affordance verdicts have always assumed.
	slices.Sort(roles)
	return global, roles
}

// passes reports whether a grant's predicate evaluates true. A nil
// program is unconditional (true). On a withheld bc every grant fails. A predicate runtime error fails
// closed (false) with a slog.Warn for operator visibility (DR-S5). The
// caller ctx is threaded into Eval (and thus into the host-function
// calls the predicate makes) so cancellation / deadlines / request
// values propagate (TKT-9NOX / PR#825 pattern).
func (r *PolicyResolver) passes(
	ctx context.Context, bc *bindingContext, prog *predicate.Program, role string,
) bool {
	if bc.withheld {
		return false
	}
	if prog == nil || isStaticGrants(ctx) {
		return true
	}
	// A clause that reads the current user cannot be honored for a caller
	// who has none: an unidentified caller is not "the user with the empty
	// id", and `entity.owner == current_user.id` against an owner that is
	// itself empty would otherwise GRANT. Refuse the grant — the direction
	// every other identity gap in this codebase takes — rather than
	// evaluate it against a placeholder. A caller with no bound Request
	// fails closed before reaching here (requestFor), so this is a backstop.
	if bc.identity() == "" && predicatefns.RequiresCurrentUser(prog) {
		return false
	}
	b, err := bc.newBindings(r.meta)
	if err != nil {
		// coverage-ignore-start: defensive: newBindings only errors from SetVar/SetFunc on constant non-empty names
		// with non-nil values, which
		// cannot fail; binding build never errors here
		slog.Warn("affordances: binding build failed; denying grant",
			"role", role, "entity", bc.entity.ID, "error", err)
		return false
		// coverage-ignore-end
	}
	if len(prog.Traversals()) > 0 {
		if IsHistoricalSubject(ctx) {
			// A past row's relations are not answered, by design: the grant
			// is denied on every row, so a warning per row would be noise.
			return false
		}
		traversal, terr := r.traversalFor(ctx, bc.entity)
		if terr != nil {
			slog.Warn("affordances: related() not answered; denying grant",
				"role", role, "entity", bc.entity.ID, "error", terr)
			return false
		}
		b.SetTraversal(traversal)
	}
	if IsHistoricalSubject(ctx) && r.countingProgs[prog] {
		return false
	}
	v, err := prog.Eval(ctx, b)
	if err != nil {
		slog.Warn("affordances: predicate eval failed; denying grant",
			"role", role, "entity", bc.entity.ID, "error", err)
		return false
	}
	boolV, ok := v.(predicate.Bool)
	if !ok {
		// coverage-ignore-start: defensive: predicate.Compile rejects any program whose top-level expression is not
		// bool, so a compiled prog always
		// evaluates to predicate.Bool; this non-bool guard is unreachable
		slog.Warn("affordances: predicate did not return bool; denying grant",
			"role", role, "entity", bc.entity.ID)
		return false
		// coverage-ignore-end
	}
	return boolV.Bool()
}

// applyFieldGrants marks each granted field allowed when its predicate
// passes. ruleKind is the denial-rule label ("read-only" or "hidden")
// recorded in attribution for fields that end up denied.
func (r *PolicyResolver) applyFieldGrants(
	ctx context.Context, bc *bindingContext, role, ruleKind string,
	grants []compiledFieldGrant, dim *dimension,
) {
	dim.optIn(ruleKind)
	for _, fg := range grants {
		if r.passes(ctx, bc, fg.program, role) {
			dim.allow(fg.field)
		} else {
			dim.observeDeny(fg.field, role)
		}
	}
}

func (r *PolicyResolver) applyOptionGrants(
	ctx context.Context, bc *bindingContext, role string,
	grants []compiledOptionGrant, dim *optionDimension,
) {
	for _, og := range grants {
		dim.optIn(og.field)
		if r.passes(ctx, bc, og.program, role) {
			dim.allow(og.field, og.option)
		} else {
			dim.observeDeny(og.field, og.option, role)
		}
	}
}

// unconditionalMetaResults is metaFieldResults with every `when:` treated
// as false: a meta field passes only when neither grant has one.
func unconditionalMetaResults(rg compiledRelationGrant, grantPassed bool) map[string]bool {
	if len(rg.fields) == 0 {
		return nil
	}
	out := make(map[string]bool, len(rg.fields))
	for _, fg := range rg.fields {
		out[fg.field] = grantPassed && fg.program == nil
	}
	return out
}

// metaFieldResults evaluates each meta-field grant's own predicate.
// A meta field is allowed only when BOTH the whole-grant predicate
// AND the meta-field predicate pass — a meta field can be more
// restrictive than its relation grant, never less. Returns
// field → passed.
func (r *PolicyResolver) metaFieldResults(
	ctx context.Context, bc *bindingContext, role string, rg compiledRelationGrant, grantPassed bool,
) map[string]bool {
	if len(rg.fields) == 0 {
		return nil
	}
	out := make(map[string]bool, len(rg.fields))
	for _, fg := range rg.fields {
		out[fg.field] = grantPassed && r.passes(ctx, bc, fg.program, role)
	}
	return out
}

// requestFor returns the per-operation [acl.Request] the request edge
// attached to ctx. It never resolves the principal itself; a missing or
// mismatched Request is an error and the callers fail closed.
func (r *PolicyResolver) requestFor(ctx context.Context) (*acl.Request, error) {
	req, err := r.declarative.RequestFrom(ctx)
	if err != nil {
		slog.WarnContext(ctx, "affordances: no resolved identity on context; denying", "err", err)
		return nil, err
	}
	return req, nil
}

// kindNoIdentity attributes the denials produced when no identity is
// attached to the context.
const kindNoIdentity = "no-identity"

// denyAllFields is the fail-closed FieldVerdicts: every declared field is
// read-only and hidden, and every enum option is denied. The body is denied
// only on an update, the one verb that judges it.
func (r *PolicyResolver) denyAllFields(entityType string, writeVerb acl.Verb) FieldVerdicts {
	universe := r.declaredFields(entityType)
	writable, visible := newDimension(), newDimension()
	writable.optIn(kindNoIdentity)
	visible.optIn(kindNoIdentity)
	options := newOptionDimension()
	enums := r.enumOptions(entityType)
	for field := range enums {
		options.optIn(field)
	}
	var out FieldVerdicts
	out.Writable, out.Attribution = writable.deny(writeUniverseFor(universe, writeVerb), out.Attribution)
	out.Visible, out.Attribution = visible.deny(universe, out.Attribution)
	out.Options, out.Attribution = options.deny(enums, out.Attribution)
	return out
}

// denyAllRelations is the fail-closed RelationVerdicts: every relation
// type in the metamodel is neither creatable nor removable.
func (r *PolicyResolver) denyAllRelations() RelationVerdicts {
	out := RelationVerdicts{Types: make(map[string]RelationVerdict, len(r.meta.Relations))}
	for relType := range r.meta.Relations {
		out.Types[relType] = RelationVerdict{
			MetaClosed:  true,
			Attribution: map[string]string{"create": kindNoIdentity, "remove": kindNoIdentity},
		}
	}
	return out
}
