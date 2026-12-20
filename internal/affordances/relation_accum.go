package affordances

import (
	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// relationAccumulator unions relation grants across roles. A relation
// type's verdict is sparse: it appears in the output only when it
// deviates from the permissive default (creatable + removable + all
// meta writable).
//
// Closed-world for relations is per (role, type): a role that declares
// relations: for the entity type makes the listed relation types
// closed-world for that role's contribution. Relation types the block
// does not list stay open for that role. Cross-role union: a relation
// operation is allowed if ANY role grants it, and a role that lists no
// grant for the type contributes through relationLifts.
type relationAccumulator struct {
	// optedInTypes are relation types some role opted into (declared a
	// grant for). Only these can be denied.
	optedInTypes map[string]bool
	// creatable / removable accumulate the union of allowed ops.
	creatable map[string]bool
	removable map[string]bool
	// metaAllowed[type][field] = true when some role grants writing
	// that meta field under a passing predicate.
	metaAllowed map[string]map[string]bool
	// metaCandidates records every meta field any role mentioned for a
	// type, so unlisted-but-mentioned fields can be denied.
	metaCandidates map[string]map[string]bool
	// metaOptedIn[type] is true when a role declared meta-field grants
	// for that relation type (closed-world for meta on that type).
	metaOptedIn map[string]bool
	// metaAll[type] is true when a role on the row declares no meta-field
	// grants for that type and may update the row: it writes every meta
	// key, so the type's meta stays open.
	metaAll map[string]bool

	denyRole map[string]string // "<type>:<dim>" → role
}

func newRelationAccumulator() *relationAccumulator {
	return &relationAccumulator{
		optedInTypes:   map[string]bool{},
		creatable:      map[string]bool{},
		removable:      map[string]bool{},
		metaAllowed:    map[string]map[string]bool{},
		metaCandidates: map[string]map[string]bool{},
		metaOptedIn:    map[string]bool{},
		metaAll:        map[string]bool{},
		denyRole:       map[string]string{},
	}
}

// observe folds one role's compiled relation grant into the union.
// createPassed and removePassed are whether the grant's whole-grant
// predicate evaluated true and the role's own condition holds on the row, for
// `update:` and `delete:`. A false one denies that dimension for this role's
// contribution (but other roles may still grant). metaPassed carries
// per-meta-field pass results (field → allowed), already AND-ed with
// createPassed by the resolver.
func (a *relationAccumulator) observe(
	role string, rg compiledRelationGrant, createPassed, removePassed bool, metaPassed map[string]bool,
) {
	rt := rg.relation
	a.optedInTypes[rt] = true

	// create/remove default to true when the grant exists and its
	// predicate passes; an explicit false denies for this role.
	if createPassed && (rg.create == nil || *rg.create) {
		a.creatable[rt] = true
	} else {
		a.recordDeny(rt, "create", role)
	}
	if removePassed && (rg.remove == nil || *rg.remove) {
		a.removable[rt] = true
	} else {
		a.recordDeny(rt, "remove", role)
	}

	// Meta-field grants are closed-world for the relation type when any
	// role declares them.
	if len(rg.fields) > 0 || rg.program != nil {
		a.metaOptedIn[rt] = true
	}
	for _, fg := range rg.fields {
		a.candidateMeta(rt, fg.field)
		if metaPassed[fg.field] {
			a.allowMeta(rt, fg.field)
		} else {
			a.denyMeta(rt, fg.field, role)
		}
	}
}

func (a *relationAccumulator) recordDeny(rt, dim, role string) {
	key := rt + ":" + dim
	if _, ok := a.denyRole[key]; !ok {
		a.denyRole[key] = role
	}
}

func (a *relationAccumulator) candidateMeta(rt, field string) {
	if a.metaCandidates[rt] == nil {
		a.metaCandidates[rt] = map[string]bool{}
	}
	a.metaCandidates[rt][field] = true
}

func (a *relationAccumulator) allowMeta(rt, field string) {
	if a.metaAllowed[rt] == nil {
		a.metaAllowed[rt] = map[string]bool{}
	}
	a.metaAllowed[rt][field] = true
	delete(a.denyRole, rt+":fields."+field)
}

func (a *relationAccumulator) denyMeta(rt, field, role string) {
	if !a.metaAllowed[rt][field] {
		a.recordDeny(rt, "fields."+field, role)
	}
}

// allowCreate records a role that may create rt edges.
func (a *relationAccumulator) allowCreate(rt string) {
	a.creatable[rt] = true
}

// allowRemove records a role that may remove rt edges.
func (a *relationAccumulator) allowRemove(rt string) {
	a.removable[rt] = true
}

// allowAllMeta records a role that writes every meta key of rt.
func (a *relationAccumulator) allowAllMeta(rt string) {
	a.metaAll[rt] = true
}

// verdicts emits the sparse per-relation-type verdict map. A type
// appears only when it deviates from the permissive default.
//
// Meta grants are an allowlist, like entity `fields:` grants: once a role
// declares meta fields for a type, every key no role grants is read-only.
// declared returns the type's declared meta properties, which are listed
// with every key a grant names so the wire can mark them, and its order
// properties, which are listed writable unless a grant names them. A key
// outside all of these is read-only through RelationVerdict.MetaClosed.
func (a *relationAccumulator) verdicts(
	declared func(rt string) (props, order []string),
) map[string]RelationVerdict {
	var out map[string]RelationVerdict
	for rt := range a.optedInTypes {
		creatable := a.creatable[rt]
		removable := a.removable[rt]

		var fields map[string]bool
		var attribution map[string]string
		closed := a.metaOptedIn[rt] && !a.metaAll[rt]
		if closed {
			fields = map[string]bool{}
			props, order := declared(rt)
			for _, field := range props {
				fields[field] = a.metaAllowed[rt][field]
			}
			for _, field := range order {
				fields[field] = true
			}
			for field := range a.metaCandidates[rt] {
				fields[field] = a.metaAllowed[rt][field]
			}
			for field, writable := range fields {
				if !writable {
					attribution = recordAttribution(attribution, "fields."+field,
						"relation-meta-read-only", a.denyRole[rt+":fields."+field])
				}
			}
		}

		// Skip types that are fully permissive (nothing deviates).
		if creatable && removable && !closed {
			continue
		}

		if !creatable {
			attribution = recordAttribution(attribution, "create",
				"relation-not-creatable", a.denyRole[rt+":create"])
		}
		if !removable {
			attribution = recordAttribution(attribution, "remove",
				"relation-not-removable", a.denyRole[rt+":remove"])
		}

		if out == nil {
			out = map[string]RelationVerdict{}
		}
		out[rt] = RelationVerdict{
			Creatable:   creatable,
			Removable:   removable,
			Fields:      fields,
			MetaClosed:  closed,
			Attribution: attribution,
		}
	}
	return out
}

// relationLifts records, for one row, the roles that give a relation type
// more than the grants folded into a relationAccumulator say. It is the
// relation side of the role union (BUG-Y5UF3K, BUG-826XOX): a role that
// declares no grant for a relation type gives what it gives when held alone,
// which is every operation its verbs on the source allow.
//
// A global role lifts create on a relation type it does not list when it
// holds create on the source, remove when it holds delete, and every meta key
// when it holds update. It also lifts every meta key when it holds update and
// its passing grant for the type names no meta fields. Only a global role
// lifts, because the relation write gate (acl.Request.AuthorizeWrite) counts
// global roles only: a role conferred on the source cannot write its edges
// alone, so its lift must not cancel what another role restricts.
type relationLifts struct {
	// global is the principal's global role set. Every global role is among
	// the row's roles, so listed holds an entry for each one with a block.
	global map[string]bool
	// listed maps a role with a relations: block for the source type to the
	// relation types the block lists.
	listed map[string]map[string]bool
	// metaOpen holds every (role, relation type) whose passing grant names no
	// meta fields.
	metaOpen map[roleRelation]bool
}

// roleRelation names one role's grant for one relation type.
type roleRelation struct {
	role, relation string
}

// apply adds every lift to acc for the relation types some role opted in.
// holds answers whether a role holds a verb on the source for edges of a
// relation type.
func (l relationLifts) apply(acc *relationAccumulator, holds func(role, rt string, verb acl.Verb) bool) {
	for role := range l.global {
		for rt := range acc.optedInTypes {
			unlisted := !l.listed[role][rt]
			if unlisted && holds(role, rt, acl.VerbCreate) {
				acc.allowCreate(rt)
			}
			if unlisted && holds(role, rt, acl.VerbDelete) {
				acc.allowRemove(rt)
			}
			metaOpen := acc.metaOptedIn[rt] && (unlisted || l.metaOpen[roleRelation{role, rt}])
			if metaOpen && holds(role, rt, acl.VerbUpdate) {
				acc.allowAllMeta(rt)
			}
		}
	}
}

// relationVerbHolder answers whether a role holds a verb on the source of bc
// for edges of a relation type. It asks what the relation write gate asks
// (relationWriteSubject in entitymanager). An identity-scoped edge belongs to
// the whole entity, so a role must hold the verb on every face the type
// declares. A content-scoped edge belongs to one face: a conditional verdict
// asks about the row's face. An unconditional verdict stands in for faces the
// caller cannot read, so it asks about every declared face for both scopes.
// A role whose own condition withholds it on the row holds no verb there.
func relationVerbHolder(
	meta *metamodel.Metamodel, bc *bindingContext, conditional bool,
) func(role, rt string, verb acl.Verb) bool {
	faces := metamodel.FacesOf(meta, bc.entity.Type)
	return func(role, rt string, verb acl.Verb) bool {
		condition := acl.VerbUpdate
		if verb == acl.VerbDelete {
			condition = acl.VerbDelete
		}
		if bc.rows.Withholds(role, condition, bc.entity.Face) {
			return false
		}
		if len(faces) == 0 || (conditional && metamodel.IsContentScoped(meta, rt)) {
			return bc.roleHoldsVerb(role, verb)
		}
		for _, face := range faces {
			if !bc.rows.Grants(role, verb, face) {
				return false
			}
		}
		return true
	}
}
