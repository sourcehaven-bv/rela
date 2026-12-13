package acl

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

// TraversalHop describes one hop of a caller-supplied relation traversal,
// before it is authorized. It is the UNGATED request — what the condition
// author asked for — which [Request.GateTraversal] turns into a
// [store.RelationPredicate] the principal is actually allowed to run.
//
// Callers build these from a compiled condition; they must never hand a
// store predicate straight to a query (see the security note on
// [store.RelationPredicate.EndpointMatch]).
type TraversalHop struct {
	// RelationTypes restricts which edges the hop follows. Empty follows
	// any type, matching [store.RelationPredicate.OfTypes].
	RelationTypes []string

	// Incoming walks the edge backwards: the hop stands on the relation's TO
	// side and lands on its FROM side (TKT-CXQEV0).
	Incoming bool

	// EntityType is the type the hop lands on. REQUIRED: the gate resolves a
	// read query for it, and there is no read query for "some type". This
	// is the same ascription that resolves a union-targeted relation, so a
	// caller that already needs it for typing has it to hand.
	EntityType string

	// Props are the endpoint property filters the author wrote.
	Props []store.PropPredicate

	// EndpointIDs restricts the hop to the entities with these ids, as
	// [store.RelationPredicate.Endpoints]. Nil leaves the id unconstrained.
	//
	// Non-nil but EMPTY is refused rather than lowered: the store reads an
	// empty Endpoints as "any endpoint", so a caller that meant "this id" and
	// lost the id (an unresolved current user, say) would otherwise widen the
	// hop to every related entity. A blank id is refused for the same reason.
	EndpointIDs []string

	// Next chains one hop further. Nil ends the chain.
	Next *TraversalHop
}

// ErrTraversalDenied reports that a traversal cannot be authorized: the
// principal may not read a traversed-to type at all, so no rows could
// match. Callers present it as "no candidate matches", which is exact:
// a hidden entity is a nonexistent one.
var ErrTraversalDenied = errors.New("acl: traversal denied")

// ErrTraversalUnsupported reports that a traversal cannot be gated for this
// principal: the far type is only PARTLY readable in a way an endpoint
// predicate cannot express (a face restriction, a disjunctive ceiling, a read
// granted through inheritance), or the property is one the principal may not
// filter on.
//
// Distinct from [ErrTraversalDenied] because "no match" is NOT a safe
// reading here: under `not related(...)` it would match every candidate and
// widen the filter. Callers surface it as an error.
var ErrTraversalUnsupported = errors.New("acl: traversal cannot be gated")

// TraversalQuery builds the query that answers a lowered traversal for rows
// of candidateType: the predicate is a [store.GraphQuery.Related] traversal
// in the first hop's direction, never HasInbound/HasOutbound, which are the
// ACL read gate and read today's edges under a read instant. Built fresh
// rather than folded into an existing query.
//
// It selects the candidates at every face (TKT-7IZHP0 A12). The callers ask
// about rows they already read, at whatever face they read them, and a
// traversal follows identity-scoped relations only (content-scoped hops are
// refused at load), whose edges are the same for every face of an id. So
// an id matches exactly when its subject row does. Narrowing the selection
// to a world would turn a subject read at a face the world does not serve
// into "no match", which `not related(...)` reads as a pass. The endpoint
// side carries its own world (see [Request.GateTraversal]).
func TraversalQuery(candidateType string, hop TraversalHop, p *store.RelationPredicate) store.GraphQuery {
	return store.GraphQuery{
		EntityType: candidateType, Faces: store.AllFaces(),
		Related: []store.DirectedRelation{{Incoming: hop.Incoming, Pred: *p}},
	}
}

// UngatedGate is [UngatedTraversal] in the shape of a traversal gate, for
// readers and binders that read everything.
func UngatedGate(_ context.Context, _ string, hop TraversalHop) (*store.RelationPredicate, error) {
	return UngatedTraversal(hop)
}

// UngatedTraversal lowers a traversal with NO authorization. It exists for
// deployments that configure no ACL policy, where every read is already
// unrestricted; anything with a policy goes through [Request.GateTraversal].
func UngatedTraversal(hop TraversalHop) (*store.RelationPredicate, error) {
	return lowerTraversal(hop, func(h TraversalHop) (*store.EndpointPredicate, error) {
		if h.EntityType == "" {
			return nil, errors.New("acl: traversal hop: entity type is required")
		}
		return &store.EndpointPredicate{EntityType: h.EntityType, Props: slices.Clone(h.Props)}, nil
	})
}

// lowerTraversal turns a hop chain into a store predicate, asking endpoint
// for each hop's endpoint filter. It is the ONE place direction and chaining
// are decided, so the gated and ungated lowerings cannot disagree about them.
func lowerTraversal(
	hop TraversalHop, endpoint func(TraversalHop) (*store.EndpointPredicate, error),
) (*store.RelationPredicate, error) {
	if hop.EndpointIDs != nil && (len(hop.EndpointIDs) == 0 || slices.Contains(hop.EndpointIDs, "")) {
		// Not ErrTraversalUnsupported: this is no principal's grant shape but
		// a caller that lost the id, and it must fail as an internal error.
		return nil, fmt.Errorf("acl: traversal hop into %q names an empty endpoint id", hop.EntityType)
	}
	match, err := endpoint(hop)
	if err != nil {
		return nil, err
	}
	if next := hop.Next; next != nil {
		nested, err := lowerTraversal(*next, endpoint)
		if err != nil {
			return nil, err
		}
		slot := &match.HasOutbound
		if next.Incoming {
			slot = &match.HasInbound
		}
		if *slot != nil {
			// The endpoint's read query already constrains its inbound
			// edges, and EndpointPredicate has one slot per direction.
			// Overwriting would drop that row gate; there is no field to
			// merge into. Refuse.
			return nil, fmt.Errorf("%w: chained incoming hop into %q collides with its read gate",
				ErrTraversalUnsupported, hop.EntityType)
		}
		*slot = nested
	}
	return &store.RelationPredicate{
		OfTypes: hop.RelationTypes, Endpoints: slices.Clone(hop.EndpointIDs), EndpointMatch: match,
	}, nil
}

// GateTraversal compiles an untrusted traversal request into a store
// predicate the principal is permitted to evaluate.
//
// # Why this exists
//
// A traversal filters on properties of entities the query does NOT return.
// Nothing about the neighbor is ever serialized, so response redaction never
// fires — the leak is the CORRELATION between the filter and the result set,
// and it is binary-searchable: repeated queries narrow a hidden value
// arbitrarily. Two secrets are at stake, both named in docs/acl-security.md:
// a hidden entity's EXISTENCE, and a redacted field's VALUE.
//
// Three rules, all required, none sufficient alone:
//
//  1. ROW GATE. Each hop's read query for its entity type is ANDed into that
//     hop, so a traversal can only match neighbors the principal may read.
//     DenyAll on any hop fails the whole traversal closed.
//  2. FIELD GATE. A property whose `visible:` grant is CONDITIONAL is not
//     filterable, at all, by anyone. The row gate does not help here: the
//     principal can see the row and still not be entitled to the value, and a
//     filter would reveal it. See [Policy.ConditionallyVisible]. The policy
//     is the Request's own, so no caller can skip this by passing none.
//  3. NO INHERITANCE EXPANSION. Every hop's gate sits inside an endpoint
//     match — a NESTED position, where no backend emits InheritThrough or
//     EntityInheritThrough. A read granted through inheritance is therefore
//     [ErrTraversalUnsupported], never silently dropped.
//
// A denied read on ANY hop returns [ErrTraversalDenied]; a read the
// predicate cannot express returns [ErrTraversalUnsupported]. Neither ever
// widens.
//
// # The request's world
//
// Every gated hop reads its endpoint in world, the world of the request the
// traversal serves, whatever selection the query that runs it carries
// ([store.EndpointPredicate.Faces]; stage-2 design section 12, RR-QUXMAF).
// The row gate folded into a hop was written for the rows a reader sees,
// which are the rows of their world. Evaluated under an AllFaces or AtFaces
// query instead, the hop would match when ANY face of the endpoint passes the
// gate, and so could grant through a face the request's world never serves.
//
// # Named faces
//
// An outgoing first hop reads edges owned by the candidate. A hop with an
// endpoint match follows identity edges only (the zero tail, see
// [store.RelationPredicate]), which every face of the candidate shares, so
// no face's content edges are read. A candidate type readable only on named
// faces is still refused; the check is conservative and kept as is. An
// incoming first hop reads the far entity's edges, and the hop gate already
// refuses a face-restricted far type.
//
//archplan:guard=authz reason="gates each hop of a relation traversal"
func (r *Request) GateTraversal(
	ctx context.Context, candidateType string, world store.WorldScope, hop TraversalHop,
) (*store.RelationPredicate, error) {
	if !hop.Incoming {
		if candidateType == "" {
			return nil, errors.New("acl: traversal: candidate type is required")
		}
		if rq := r.ReadQuery(ctx, candidateType); rq.namedFacesOnSomeRow() {
			return nil, fmt.Errorf("%w: %q is readable only on named faces, whose edges a traversal cannot read",
				ErrTraversalUnsupported, candidateType)
		}
	}
	return lowerTraversal(hop, func(h TraversalHop) (*store.EndpointPredicate, error) {
		m, err := r.gateHop(ctx, h)
		if err != nil {
			return nil, err
		}
		m.Faces = store.InWorld(world)
		return m, nil
	})
}

// gateHop builds one hop's endpoint filter: the author's props plus the rows
// of h.EntityType this principal may read.
func (r *Request) gateHop(ctx context.Context, hop TraversalHop) (*store.EndpointPredicate, error) {
	if hop.EntityType == "" {
		// Without a type there is nothing to authorize against. Refusing is
		// the only safe reading: resolving "any type" would mean composing no
		// read query, i.e. an ungated traversal.
		return nil, errors.New("acl: traversal hop: entity type is required")
	}

	// TWO field checks, and both are needed.
	//
	// The policy-wide one is load-time and principal-independent (see
	// ConditionallyVisible). The ceiling one is necessarily per-principal: a
	// client attenuated by `client_baselines` / `scope_grants` may be denied a
	// field its USER holds unconditionally, and the policy-wide question
	// cannot see that. Without it a traversal filter would reach further than
	// a plain read for the same principal, which is precisely what the
	// ceiling exists to prevent — and it only ever narrows, so refusing more
	// for an attenuated client is the correct direction.
	ceiling := r.FieldCeilingFor(hop.EntityType)
	for _, p := range hop.Props {
		if r.d.policy.ConditionallyVisible(hop.EntityType, p.Property) {
			return nil, fmt.Errorf(
				"%w: property %q on %q is not unconditionally visible and cannot be filtered on",
				ErrTraversalUnsupported, p.Property, hop.EntityType)
		}
		if ceilingHidesField(ceiling, p.Property) {
			return nil, fmt.Errorf(
				"%w: property %q on %q is hidden by the client ceiling %q and cannot be filtered on",
				ErrTraversalUnsupported, p.Property, hop.EntityType, ceiling.Baseline)
		}
	}

	return foldHop(hop, r.ReadQuery(ctx, hop.EntityType))
}

// foldHop folds rq, the read query of hop.EntityType, into hop's endpoint
// filter, or refuses a read query an endpoint cannot carry.
func foldHop(hop TraversalHop, rq ReadQueryResult) (*store.EndpointPredicate, error) {
	if rq.DenyAll {
		return nil, ErrTraversalDenied
	}
	// A face-restricted read means only SOME content states of the endpoint
	// are readable. The traversal stamps the request world on the endpoint,
	// not a face ceiling, so it cannot express the restriction. Checked before the query is
	// folded so the refusal cannot be reached with a half-built predicate.
	if len(rq.Faces) > 0 {
		return nil, fmt.Errorf("%w: read of %q is face-restricted", ErrTraversalUnsupported, hop.EntityType)
	}
	// A disjunctive authorization ceiling cannot be expressed inside a single
	// endpoint predicate without flattening it into an OR that
	// EndpointPredicate has no field for.
	if !rq.AllowAll && rq.Query != nil && len(rq.Query.Any) > 0 {
		return nil, fmt.Errorf("%w: read of %q is a disjunction", ErrTraversalUnsupported, hop.EntityType)
	}
	if !rq.AllowAll && rq.Query != nil && !foldsIntoEndpoint(*rq.Query) {
		return nil, fmt.Errorf("%w: read of %q constrains more than an endpoint can carry",
			ErrTraversalUnsupported, hop.EntityType)
	}

	// COPY the caller's props rather than aliasing them. `append` onto the
	// caller's slice may write into its spare capacity, so a TraversalHop
	// reused across two gate calls would have one call's ACL predicates
	// silently overwritten by the next — and the surviving predicate would
	// be the WRONG principal's.
	props := make([]store.PropPredicate, len(hop.Props), len(hop.Props)+len(readQueryProps(rq)))
	copy(props, hop.Props)
	match := &store.EndpointPredicate{EntityType: hop.EntityType, Props: props}

	// Fold the parts of the read query that constrain WHICH ROWS are
	// readable. AllowAll contributes nothing, which is correct rather than an
	// omission.
	if !rq.AllowAll && rq.Query != nil {
		match.Props = append(match.Props, rq.Query.Props...)
		if inb := rq.Query.HasInbound; inb != nil {
			if len(inb.InheritThrough) > 0 || len(inb.EntityInheritThrough) > 0 {
				// See rule 3: this sits in a nested position on every hop,
				// where every backend refuses the expansion.
				return nil, fmt.Errorf("%w: read of %q is granted through inheritance",
					ErrTraversalUnsupported, hop.EntityType)
			}
			// A copy marked as a gate: under a read instant it reads
			// today's edges while the hop reads the instant (DEC-TDEF3GD).
			gate := *inb
			gate.Gate = true
			match.HasInbound = &gate
		}
	}
	return match, nil
}

// foldsIntoEndpoint reports whether a read query uses only the fields gateHop
// folds into an endpoint (EntityType, Props, HasInbound). Anything else is a
// constraint the traversal would silently drop, leaving it wider than a plain
// read, so a new GraphQuery field is refused here until gateHop handles it.
func foldsIntoEndpoint(q store.GraphQuery) bool {
	// SkipUnreadable does not survive the fold, and that is the safe side:
	// an endpoint never skips an unreadable row, so a traversal over one
	// fails instead of reading "not related" (BUG-HTSW37Q).
	q.EntityType, q.Props, q.HasInbound, q.SkipUnreadable = "", nil, nil, false
	return reflect.ValueOf(q).IsZero()
}

// ConditionallyVisible reports whether a
// property's read visibility is anything less than unconditional for EVERY
// role, in which case it must not be filterable.
//
// Two ways a field can be non-public, and BOTH have to be caught:
//
//  1. A `visible:` grant carrying a `when:` — visibility depends on the row.
//  2. A role declaring a `visible:` block for the type that does NOT list the
//     property. `visible:` is a CLOSED WORLD per role (see
//     applyFieldGrants in internal/affordances/resolver.go, which opts the
//     whole dimension in as soon as a role declaresVisible): everything the
//     role does not name is hidden, with no `when:` string anywhere to find.
//
// Another role a reader holds can reopen such a field, because field
// verdicts are the union over the reader's roles (BUG-Y5UF3K). That does not
// weaken either case: a reader who holds only the restricting role still has
// the field hidden, so "some reader cannot see it" stays true.
//
// Case 2 is the likelier spelling — an operator writes `visible: [name,
// title]` intending `salary` to be hidden — and it is the one a
// `when:`-only check silently misses, returning "filterable" for exactly the
// fields that are most thoroughly hidden.
//
// The question is deliberately POLICY-WIDE and principal-independent. A
// per-principal answer would make the set of filterable properties vary by
// role, so two principals would get different compile results for the same
// condition — and the one who could filter would be an oracle for the one who
// could not. Asking of the policy instead means the refusal is a property of
// the SCHEMA, reported identically to everyone, which is also what lets it be
// a load-time error rather than a request-time one. It is NOT a substitute
// for the per-principal ceiling check; see [Request.GateTraversal].
//
// That argument is about a condition compiled once and shared by every
// principal. A list filter or sort that one principal sends is different: it
// may be judged per principal (affordances.PolicyResolver.FieldVisibleOnEveryRow),
// because that answer depends only on the policy and the caller's own roles,
// which the caller already knows, and never on a row.
func (p *Policy) ConditionallyVisible(entityType, property string) bool {
	if p == nil {
		return false
	}
	for _, role := range p.Roles {
		grants, declared := role.Visible[entityType]
		if !declared {
			// This role gates no fields on the type, so it hides nothing.
			continue
		}
		granted := false
		for _, g := range grants {
			if g.Field != property {
				continue
			}
			if g.When != "" {
				return true // case 1: conditional
			}
			granted = true
		}
		if !granted {
			return true // case 2: closed world, not listed
		}
	}
	return false
}

// FieldRestricted reports whether the policy may hide property of
// entityType from some reader, by a role or by a client ceiling. Callers
// turn a value into something every reader of another surface sees (a flow
// run's state, a realtime trigger's message, a channel role decided by the
// value), so the property is restricted when:
//
//   - a role's `visible:` block for the type leaves it out, or lists it
//     only under a `when:`;
//   - a role's `visible:` block is keyed by a face of the type (type@face)
//     or by every type ("*"). The affordance resolver refuses such a key at
//     load; it restricts every property here so the answer stays safe if
//     that changes;
//   - a client baseline's closed-world `visible:` leaves it out, or its
//     `redact:` names it.
//
// A property that every role's `visible:` block for the type lists without
// a `when:` is not restricted: a role without a block shows every property,
// and the role union only adds, so no reader of a row is denied it on a
// live read. TestFieldRestricted_AgreesWithFieldVerdicts (affordances) pins
// this against the read path.
//
// Like [Policy.ConditionallyVisible] the answer is policy-wide and
// principal-independent, so a refusal built on it is a load-time property
// of the configuration.
//
// Nil: accepted, restricts nothing (no acl.yaml).
func (p *Policy) FieldRestricted(entityType, property string) bool {
	if p == nil {
		return false
	}
	for _, role := range p.Roles {
		for key, grants := range role.Visible {
			if !grantKeyApplies(key, entityType) {
				continue
			}
			if key != entityType {
				return true // a face or "*" key
			}
			if !showsUnconditionally(grants, property) {
				return true
			}
		}
	}
	for _, b := range p.ClientBaselines {
		for key, fields := range b.Visible {
			if grantKeyApplies(key, entityType) && !slices.Contains(fields, property) {
				return true
			}
		}
		for key, fields := range b.Redact {
			if grantKeyApplies(key, entityType) && slices.Contains(fields, property) {
				return true
			}
		}
	}
	return false
}

// showsUnconditionally reports whether grants list property without a
// `when:`.
func showsUnconditionally(grants []FieldGrant, property string) bool {
	return slices.ContainsFunc(grants, func(g FieldGrant) bool {
		return g.Field == property && g.When == ""
	})
}

// GrantKeyApplies reports whether an acl.yaml grant key names entityType:
// the type itself, one of its faces (type@face), or every type.
func GrantKeyApplies(key, entityType string) bool {
	return key == entityType || key == "*" || strings.HasPrefix(key, entityType+"@")
}

func grantKeyApplies(key, entityType string) bool { return GrantKeyApplies(key, entityType) }

// ceilingHidesField reports whether a compiled field ceiling withholds
// property. Visible is a CLOSED WORLD when non-nil (anything unlisted is
// hidden); Redact is a denial list.
func ceilingHidesField(c FieldCeiling, property string) bool {
	if !c.Constrains() {
		return false
	}
	if slices.Contains(c.Redact, property) {
		return true
	}
	return c.Visible != nil && !slices.Contains(c.Visible, property)
}

// readQueryProps returns the read query's own property predicates, or nil.
// Used only to size the copy in GateTraversal.
func readQueryProps(rq ReadQueryResult) []store.PropPredicate {
	if rq.AllowAll || rq.Query == nil {
		return nil
	}
	return rq.Query.Props
}
