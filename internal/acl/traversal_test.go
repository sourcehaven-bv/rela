package acl

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// gateFixture builds a store + policy where alice may read concepts globally
// and bob may not read them at all. Both are users; the policy is supplied by
// the caller so each test can vary one dimension.
func gateFixture(t *testing.T, p *Policy) (*Declarative, context.Context) {
	t.Helper()
	ctx := context.Background()
	st := memstore.New()
	for _, e := range []*entity.Entity{
		{ID: "alice", Type: "user"}, {ID: "bob", Type: "user"},
		{ID: "CON-1", Type: "concept"}, {ID: "TKT-1", Type: "ticket"},
	} {
		if err := st.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	d, err := NewDeclarative(p, aclstore.MustNewGraph(st), st)
	if err != nil {
		t.Fatalf("NewDeclarative: %v", err)
	}
	return d, ctx
}

func requestFor(ctx context.Context, t *testing.T, d *Declarative, user string) *Request {
	t.Helper()
	req, err := d.ForIdentity(identityFor(ctx, t, d, principal.Principal{User: user, Tool: principal.ToolDataEntry}))
	if err != nil {
		t.Fatalf("ForIdentity: %v", err)
	}
	return req
}

// A principal who may not read the traversed-to type must not be able to
// traverse to it. This is the core of the inference channel: the traversal
// returns TICKETS, so nothing about the concept is ever serialized and
// response redaction never fires — only this gate stands between the caller
// and a filter that reveals a hidden entity's properties.
func TestGateTraversal_DeniedWhenTargetTypeUnreadable(t *testing.T) {
	d, ctx := gateFixture(t, &Policy{
		Roles:       map[string]RoleDef{"reader": {Read: []string{"ticket"}}},
		Assignments: map[string]string{"bob": "reader"},
	})
	_, err := requestFor(ctx, t, d, "bob").GateTraversal(ctx, "ticket", store.TrivialScope(), TraversalHop{
		RelationTypes: []string{"caused-by"},
		EntityType:    "concept",
		Props: []store.PropPredicate{
			{Property: "status", Op: store.PropEqual, Value: "secret", Scalar: true},
		},
	})
	if !errors.Is(err, ErrTraversalDenied) {
		t.Fatalf("traversal to an unreadable type must be denied, got err=%v", err)
	}
}

// The permitted case still has to WORK, or the gate is just a refusal.
func TestGateTraversal_AllowsReadableTargetAndKeepsTheFilter(t *testing.T) {
	d, ctx := gateFixture(t, &Policy{
		Roles:       map[string]RoleDef{"reader": {Read: []string{"ticket", "concept"}}},
		Assignments: map[string]string{"alice": "reader"},
	})
	got, err := requestFor(ctx, t, d, "alice").GateTraversal(ctx, "ticket", store.TrivialScope(), TraversalHop{
		RelationTypes: []string{"caused-by"},
		EntityType:    "concept",
		Props: []store.PropPredicate{
			{Property: "status", Op: store.PropEqual, Value: "open", Scalar: true},
		},
	})
	if err != nil {
		t.Fatalf("GateTraversal: %v", err)
	}
	if got.EndpointMatch == nil || got.EndpointMatch.EntityType != "concept" {
		t.Fatalf("endpoint match not composed: %+v", got)
	}
	if len(got.EndpointMatch.Props) != 1 || got.EndpointMatch.Props[0].Value != "open" {
		t.Fatalf("author's filter not preserved: %+v", got.EndpointMatch.Props)
	}
	// The gate must never emit the inheritance expansions: they are anchored
	// on the query's own entity type and re-anchoring them mid-traversal
	// changes who inherits from whom.
	if len(got.EndpointMatch.Props) > 0 && got.InheritThrough != nil {
		t.Fatalf("gate emitted an endpoint-side inheritance expansion: %+v", got)
	}
	if got.EntityInheritThrough != nil {
		t.Fatalf("gate emitted an entity-side inheritance expansion: %+v", got)
	}
}

// A conditional `visible:` grant means the VALUE is a secret even on a row the
// principal may read, so the property must not be filterable — by anyone. The
// refusal is policy-wide, not per-principal: a per-principal answer would make
// the privileged caller an oracle for the unprivileged one.
func TestGateTraversal_RefusesConditionallyVisibleProperty(t *testing.T) {
	p := &Policy{
		Roles: map[string]RoleDef{
			"reader": {
				Read: []string{"ticket", "concept"},
				Visible: map[string][]FieldGrant{
					"concept": {{Field: "salary", When: "has_role(current_user, entity, 'hr')"}},
				},
			},
		},
		Assignments: map[string]string{"alice": "reader"},
	}
	d, ctx := gateFixture(t, p)
	_, err := requestFor(ctx, t, d, "alice").GateTraversal(ctx, "ticket", store.TrivialScope(), TraversalHop{
		EntityType: "concept",
		Props: []store.PropPredicate{
			{Property: "salary", Op: store.PropEqual, Value: "100000", Scalar: true},
		},
	})
	if !errors.Is(err, ErrTraversalUnsupported) {
		t.Fatalf("filtering a conditionally-visible property must be refused as unsupported, got %v", err)
	}

	// An UNCONDITIONALLY visible property on the same type stays filterable —
	// the rule targets conditional grants, not the `visible:` key itself.
	p.Roles["reader"].Visible["concept"] = append(
		p.Roles["reader"].Visible["concept"], FieldGrant{Field: "status"})
	if _, err := requestFor(ctx, t, d, "alice").GateTraversal(ctx, "ticket", store.TrivialScope(), TraversalHop{
		EntityType: "concept",
		Props:      []store.PropPredicate{{Property: "status", Op: store.PropEqual, Value: "open"}},
	}); err != nil {
		t.Fatalf("unconditional visible property must stay filterable: %v", err)
	}
}

// A hop with no entity type cannot be authorized against anything, so it must
// be refused rather than composed with no read query.
func TestGateTraversal_RequiresAnEntityType(t *testing.T) {
	d, ctx := gateFixture(t, &Policy{
		Roles:       map[string]RoleDef{"reader": {Read: []string{"ticket", "concept"}}},
		Assignments: map[string]string{"alice": "reader"},
	})
	if _, err := requestFor(ctx, t, d, "alice").GateTraversal(ctx, "ticket", store.TrivialScope(), TraversalHop{
		RelationTypes: []string{"caused-by"},
	}); err == nil {
		t.Fatal("a typeless hop must be refused")
	}
}

// Every hop of a chain is gated independently: a chain whose FIRST hop is
// readable and whose SECOND is not must fail closed, or the chain becomes the
// bypass for the gate on its own target.
func TestGateTraversal_GatesEveryHopOfAChain(t *testing.T) {
	d, ctx := gateFixture(t, &Policy{
		Roles:       map[string]RoleDef{"reader": {Read: []string{"ticket", "concept"}}},
		Assignments: map[string]string{"alice": "reader"},
	})
	_, err := requestFor(ctx, t, d, "alice").GateTraversal(ctx, "ticket", store.TrivialScope(), TraversalHop{
		RelationTypes: []string{"caused-by"},
		EntityType:    "concept",
		Next: &TraversalHop{
			RelationTypes: []string{"owned-by"},
			EntityType:    "person", // not readable by this role
		},
	})
	if !errors.Is(err, ErrTraversalDenied) {
		t.Fatalf("an unreadable SECOND hop must deny the whole chain, got err=%v", err)
	}
}

// A face-restricted read folds into a gate on those faces.
func TestGateTraversal_FaceRestrictedReadGatesTheFaces(t *testing.T) {
	d, ctx := gateFixture(t, &Policy{
		Roles: map[string]RoleDef{
			"reader": {Read: []string{"ticket", "concept@published"}},
		},
		Assignments: map[string]string{"alice": "reader"},
	})
	got, err := requestFor(ctx, t, d, "alice").GateTraversal(ctx, "ticket", store.TrivialScope(), TraversalHop{
		EntityType: "concept",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []store.GraphBranch{{FaceIn: []entity.Face{"published"}}}
	if !reflect.DeepEqual(got.EndpointMatch.Any, want) {
		t.Fatalf("gate = %+v, want %+v", got.EndpointMatch.Any, want)
	}
}

// ConditionallyVisible is the policy-wide question the field gate asks. A nil
// policy answers false so a caller with no policy is not silently refused
// every property.
func TestConditionallyVisible(t *testing.T) {
	var nilPolicy *Policy
	if nilPolicy.ConditionallyVisible("concept", "salary") {
		t.Fatal("nil policy must report false")
	}

	// `visible:` is a CLOSED WORLD per role: a role declaring it hides every
	// field it does not list, with no `when:` anywhere to find. Both that and
	// the conditional case must refuse filtering.
	p := &Policy{Roles: map[string]RoleDef{
		"staff": {Visible: map[string][]FieldGrant{
			"person": {{Field: "name"}, {Field: "secret", When: "x == 1"}},
		}},
		// Declares nothing for person, so it hides nothing there.
		"other": {Visible: map[string][]FieldGrant{"concept": {{Field: "title"}}}},
	}}

	for _, tc := range []struct {
		name, entityType, property string
		want                       bool
	}{
		{"unconditional grant stays filterable", "person", "name", false},
		{"conditional grant is refused", "person", "secret", true},
		{"closed world: unlisted field is refused", "person", "salary", true},
		{"type nobody gates is filterable", "widget", "anything", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.ConditionallyVisible(tc.entityType, tc.property); got != tc.want {
				t.Fatalf("ConditionallyVisible(%q, %q) = %v, want %v",
					tc.entityType, tc.property, got, tc.want)
			}
		})
	}
}

func TestFieldRestricted(t *testing.T) {
	var nilPolicy *Policy
	if nilPolicy.FieldRestricted("page", "title") {
		t.Fatal("a nil policy restricted a field")
	}
	p := &Policy{
		Roles: map[string]RoleDef{
			"a": {Visible: map[string][]FieldGrant{"page@draft": {{Field: "title"}}}},
			"b": {Visible: map[string][]FieldGrant{"account": {
				{Field: "terms_accepted"}, {Field: "name"}, {Field: "status", When: "entity.owner == 'x'"},
			}}},
			"c": {Visible: map[string][]FieldGrant{"account": {{Field: "terms_accepted"}, {Field: "status"}}}},
			"d": {Read: []string{"account"}},
			"e": {Visible: map[string][]FieldGrant{"item": {
				{Field: "code", When: "entity.owner == 'x'"}, {Field: "code"},
			}}},
			"f": {Visible: map[string][]FieldGrant{
				"page":       {{Field: "title"}},
				"page@draft": {{Field: "title"}},
			}},
		},
		ClientBaselines: map[string]ClientBaseline{
			"apps": {AppliesTo: []string{"app"}, Restriction: Restriction{
				Visible: map[string][]string{"incident": {"title"}},
				Redact:  map[string][]string{"datalek": {"notes"}},
			}},
		},
	}
	for _, tc := range []struct {
		name, typ, prop string
		want            bool
	}{
		{"listed under a face key of a role's visible:", "page", "title", true},
		{"unlisted under a role's visible:", "page", "owner", true},
		{"listed in a baseline's closed world", "incident", "title", false},
		{"left out of a baseline's closed world", "incident", "owner", true},
		{"named by a baseline's redact:", "datalek", "notes", true},
		{"not named by a baseline's redact:", "datalek", "owner", false},
		{"a type nothing gates", "risico", "owner", false},
		{"listed without a when by every role's visible:", "account", "terms_accepted", false},
		{"listed by one role's visible: and left out by another's", "account", "name", true},
		{"listed by one role and shown only under a when by another", "account", "status", true},
		{"left out of every role's visible:", "account", "org_id", true},
		{"listed both with and without a when", "item", "code", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.FieldRestricted(tc.typ, tc.prop); got != tc.want {
				t.Fatalf("FieldRestricted(%s, %s) = %v; want %v", tc.typ, tc.prop, got, tc.want)
			}
		})
	}
	wild := &Policy{Roles: map[string]RoleDef{"w": {Visible: map[string][]FieldGrant{"*": {{Field: "title"}}}}}}
	if !wild.FieldRestricted("risico", "title") {
		t.Error(`a role's visible: on "*" restricts every type, listed or not`)
	}
}

// The gate must not write into the caller's Props backing array.
//
// Today readQuery never populates Query.Props (it constrains rows through
// HasInbound), so the fold appends nothing and the alias is harmless. That is
// exactly why this is pinned: the day a read query grows a property
// constraint, an aliasing append would write the ACL's predicate into the
// caller's spare capacity, and a TraversalHop reused across two gate calls
// would keep the WRONG principal's predicate — a cross-request authorization
// bleed that no existing test would catch.
//
// Asserted structurally (the gate returns a distinct backing array) rather
// than by observing a mutation, so it holds before the latent bug is
// reachable rather than after.
func TestGateTraversal_DoesNotAliasCallerProps(t *testing.T) {
	d, ctx := gateFixture(t, &Policy{
		Roles:       map[string]RoleDef{"reader": {Read: []string{"ticket", "concept"}}},
		Assignments: map[string]string{"alice": "reader"},
	})

	props := make([]store.PropPredicate, 0, 8) // spare capacity: what makes append write in place
	props = append(props, store.PropPredicate{
		Property: "status", Op: store.PropEqual, Value: "open", Scalar: true,
	})
	hop := TraversalHop{RelationTypes: []string{"caused-by"}, EntityType: "concept", Props: props}

	got, err := requestFor(ctx, t, d, "alice").GateTraversal(ctx, "ticket", store.TrivialScope(), hop)
	if err != nil {
		t.Fatalf("gate: %v", err)
	}
	if len(got.EndpointMatch.Props) == 0 {
		t.Fatal("expected the author's filter to survive")
	}
	if &got.EndpointMatch.Props[0] == &hop.Props[0] {
		t.Fatal("gate aliased the caller's Props slice; a later fold would write into its spare capacity")
	}
	if len(hop.Props) != 1 || hop.Props[0].Value != "open" {
		t.Fatalf("gate mutated the caller's hop: %+v", hop.Props)
	}
}

// A client attenuated by `client_baselines` must not filter on a field the
// ceiling hides, even when the USER it acts as holds that field
// unconditionally. Without this the traversal reaches further than a plain
// read for the same principal — the ceiling only ever narrows, so refusing
// more for an attenuated client is the correct direction.
func TestGateTraversal_RefusesFieldHiddenByTheClientCeiling(t *testing.T) {
	p := &Policy{
		Roles: map[string]RoleDef{
			// Alice's own grant is UNCONDITIONAL, so the policy-wide field
			// check says "filterable". Only the ceiling knows better.
			"reader": {Read: []string{"ticket", "concept"}},
		},
		Assignments: map[string]string{"alice": "reader"},
		ClientBaselines: map[string]ClientBaseline{
			"app": {
				AppliesTo:   []string{"app"},
				Restriction: Restriction{Redact: map[string][]string{"concept": {"salary"}}},
			},
		},
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("policy must load: %v", err)
	}
	d, ctx := gateFixture(t, p)

	attenuated, err := d.ForIdentity(identityFor(t.Context(), t, d, principal.VerifiedFrom("alice", principal.ToolDataEntry,
		principal.Claims{PrincipalType: "app"})))
	if err != nil {
		t.Fatalf("ForIdentity: %v", err)
	}

	hop := TraversalHop{
		RelationTypes: []string{"caused-by"},
		EntityType:    "concept",
		Props: []store.PropPredicate{
			{Property: "salary", Op: store.PropEqual, Value: "250000", Scalar: true},
		},
	}
	if _, err := attenuated.GateTraversal(ctx, "ticket", store.TrivialScope(), hop); !errors.Is(err, ErrTraversalUnsupported) {
		t.Fatal("an attenuated client must not filter on a ceiling-redacted field")
	}

	// The same hop through the UNATTENUATED user is allowed: the ceiling is
	// what refuses, not the property itself.
	if _, err := requestFor(ctx, t, d, "alice").GateTraversal(ctx, "ticket", store.TrivialScope(), hop); err != nil {
		t.Fatalf("the unattenuated user must still filter on it: %v", err)
	}
}

// relationGrantedConcepts is a policy under which bob reads concepts ONLY
// through a role-relation, so the concept read query carries a HasInbound
// predicate — the shape an incoming hop can collide with.
func relationGrantedConcepts(inherit bool) *Policy {
	p := &Policy{
		Roles: map[string]RoleDef{
			"reader": {Read: []string{"ticket", "feature"}},
			"editor": {Read: []string{"concept"}},
		},
		RoleRelations: map[string]RoleRelationDef{"editor-of": {Confers: "editor"}},
		Assignments:   map[string]string{"bob": "reader"},
	}
	if inherit {
		p.InheritRolesThrough = []string{"part-of"}
	}
	return p
}

// A traversal is a Related entry in the first hop's direction, never the
// HasInbound/HasOutbound slots: those are the ACL read gate, which reads
// today's edges under a read instant while a traversal reads the instant
// (DEC-TDEF3GD). TraversalQuery decides it so no caller can put a hop in the
// wrong direction or the gate's slot.
func TestTraversalQuery_PlacesByDirection(t *testing.T) {
	hop := TraversalHop{RelationTypes: []string{"implements"}, Incoming: true, EntityType: "ticket"}
	p, err := UngatedTraversal(hop)
	if err != nil {
		t.Fatal(err)
	}
	for _, incoming := range []bool{true, false} {
		hop.Incoming = incoming
		q := TraversalQuery("feature", hop, p)
		if q.EntityType != "feature" || q.HasInbound != nil || q.HasOutbound != nil || len(q.Related) != 1 ||
			q.Related[0].Incoming != incoming || !reflect.DeepEqual(q.Related[0].Pred, *p) {

			t.Fatalf("incoming=%v hop misplaced: %+v", incoming, q)
		}
	}
}

// TKT-7IZHP0 A12: the candidate selection spans every face, so a subject
// held at a face no world would pick still matches on its identity edge.
// Selecting a world instead would make it "no match", which `not related`
// reads as a pass.
func TestTraversalQuery_MatchesASubjectAtAnyFace(t *testing.T) {
	ctx := context.Background()
	st := memstore.New()
	for _, e := range []*entity.Entity{
		{ID: "PG-1", Type: "page", Face: "draft"},
		{ID: "alice", Type: "user"},
	} {
		if err := st.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	key := entity.RelationKey{From: "PG-1", Type: "owned-by", To: "alice"}
	if _, err := st.CreateRelation(ctx, key, &store.RelationData{}); err != nil {
		t.Fatal(err)
	}
	hop := TraversalHop{RelationTypes: []string{"owned-by"}, EntityType: "user"}
	p, err := UngatedTraversal(hop)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.MatchingIDs(ctx, st, TraversalQuery("page", hop, p), []string{"PG-1"})
	if err != nil {
		t.Fatal(err)
	}
	if !got["PG-1"] {
		t.Fatalf("PG-1@draft must match its identity edge, got %v", got)
	}
}

// A chained hop goes in the endpoint's slot for ITS direction.
func TestGateTraversal_ChainPlacesEachHopByDirection(t *testing.T) {
	d, ctx := gateFixture(t, &Policy{
		Roles:       map[string]RoleDef{"reader": {Read: []string{"ticket", "feature", "concept"}}},
		Assignments: map[string]string{"alice": "reader"},
	})
	// concept <-requires- feature <-implements- ticket
	got, err := requestFor(ctx, t, d, "alice").GateTraversal(ctx, "ticket", store.TrivialScope(), TraversalHop{
		RelationTypes: []string{"requires"}, Incoming: true, EntityType: "feature",
		Next: &TraversalHop{RelationTypes: []string{"implements"}, Incoming: true, EntityType: "ticket"},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := got.EndpointMatch
	if m.HasOutbound != nil || m.HasInbound == nil || m.HasInbound.EndpointMatch.EntityType != "ticket" {
		t.Fatalf("chained incoming hop not in the inbound slot: %+v", m)
	}
}

// A chained incoming hop into a type whose read gate also reads incoming
// edges keeps both: the hop in the inbound slot and the gate in Any.
func TestGateTraversal_ChainedIncomingHopKeepsTheReadGate(t *testing.T) {
	d, ctx := gateFixture(t, relationGrantedConcepts(false))
	got, err := requestFor(ctx, t, d, "bob").GateTraversal(ctx, "ticket", store.TrivialScope(), TraversalHop{
		RelationTypes: []string{"requires"}, EntityType: "concept",
		Next: &TraversalHop{RelationTypes: []string{"about"}, Incoming: true, EntityType: "ticket"},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := got.EndpointMatch
	if m.HasInbound == nil || !slices.Equal(m.HasInbound.OfTypes, []string{"about"}) {
		t.Fatalf("the chained hop must sit in the inbound slot, got %+v", m)
	}
	if len(m.Any) != 1 || m.Any[0].HasInbound == nil || !slices.Equal(m.Any[0].HasInbound.OfTypes, []string{"editor-of"}) {
		t.Fatalf("the concept read gate must ride on the endpoint, got %+v", m)
	}
}

// Every hop's gate is nested, where no backend expands inheritance, so a read
// granted through inheritance is refused even on a single hop — never
// dropped, which would widen it.
func TestGateTraversal_InheritedReadIsRefusedOnASingleHop(t *testing.T) {
	d, ctx := gateFixture(t, relationGrantedConcepts(true))
	_, err := requestFor(ctx, t, d, "bob").GateTraversal(ctx, "ticket", store.TrivialScope(), TraversalHop{
		RelationTypes: []string{"requires"}, EntityType: "concept",
	})
	if !errors.Is(err, ErrTraversalUnsupported) {
		t.Fatalf("expected ErrTraversalUnsupported, got %v", err)
	}
}

func TestUngatedTraversal_RequiresAnEntityTypeOnEveryHop(t *testing.T) {
	if _, err := UngatedTraversal(TraversalHop{
		EntityType: "feature", Next: &TraversalHop{Incoming: true},
	}); err == nil {
		t.Fatal("a typeless chained hop must be refused")
	}
}

// An outgoing first hop reads the candidate's own default-state edges, which
// include its default face's content edges. A reader granted only named faces
// of the candidate type must not match on them. An incoming first hop reads
// the far entity's edges and stays allowed.
func TestGateTraversal_OutgoingFromFaceRestrictedCandidateIsRefused(t *testing.T) {
	d, ctx := gateFixture(t, &Policy{
		Roles: map[string]RoleDef{
			"reader": {Read: []string{"ticket@published", "concept"}},
		},
		Assignments: map[string]string{"alice": "reader"},
	})
	req := requestFor(ctx, t, d, "alice")
	hop := TraversalHop{RelationTypes: []string{"caused-by"}, EntityType: "concept"}
	if _, err := req.GateTraversal(ctx, "ticket", store.TrivialScope(), hop); !errors.Is(err, ErrTraversalUnsupported) {
		t.Fatalf("outgoing hop from a face-restricted candidate: want ErrTraversalUnsupported, got %v", err)
	}
	hop.Incoming = true
	if _, err := req.GateTraversal(ctx, "ticket", store.TrivialScope(), hop); err != nil {
		t.Fatalf("incoming hop from a face-restricted candidate: %v", err)
	}
	hop.Incoming = false
	if _, err := req.GateTraversal(ctx, "", store.TrivialScope(), hop); err == nil {
		t.Fatal("an outgoing hop with no candidate type must be refused")
	}
}

// A read-query field gateHop does not fold would be dropped silently, leaving
// the traversal wider than a plain read. It must be refused instead.
func TestFoldsIntoEndpoint(t *testing.T) {
	edge := &store.RelationPredicate{OfTypes: []string{"editor-of"}}
	ok := store.GraphQuery{
		EntityType: "concept", HasInbound: edge,
		Any: []store.GraphBranch{{HasInbound: edge}}, SkipUnreadable: true,
	}
	if !foldsIntoEndpoint(ok) || !foldsIntoEndpoint(store.GraphQuery{HasInbound: edge, HasOutbound: edge}) {
		t.Fatal("the type, the edges and Any must fold")
	}
	wider := ok
	wider.Props = []store.PropPredicate{{Property: "status", Op: store.PropEqual, Value: "x"}}
	if foldsIntoEndpoint(wider) {
		t.Fatal("Props must not fold")
	}
}

// foldHop refuses a read query whose shape would admit more rows in an
// endpoint than in a list.
func TestFoldHop_RefusesWhatItCannotCarry(t *testing.T) {
	edge := &store.RelationPredicate{OfTypes: []string{"owns"}, Endpoints: []string{"bob"}}
	inherited := *edge
	inherited.EntityInheritThrough = []string{"contains"}
	published := []entity.Face{"published"}
	for name, rq := range map[string]ReadQueryResult{
		"no query":       {},
		"no constraint":  {Query: &store.GraphQuery{EntityType: "x"}},
		"own properties": {Query: &store.GraphQuery{Props: []store.PropPredicate{{Property: "a"}}, HasInbound: edge}},
		"edge beside branches": {Query: &store.GraphQuery{
			HasOutbound: edge, Any: []store.GraphBranch{{HasInbound: edge}},
		}},
		"inheritance":              {Query: &store.GraphQuery{HasInbound: &inherited}},
		"inheritance in a branch":  {Query: &store.GraphQuery{Any: []store.GraphBranch{{HasInbound: edge}, {HasInbound: &inherited}}}},
		"faces outside the branch": {Faces: published, Query: &store.GraphQuery{Any: []store.GraphBranch{{HasInbound: edge}}}},
	} {
		t.Run(name, func(t *testing.T) {
			if m, err := foldHop(TraversalHop{EntityType: "x"}, rq); !errors.Is(err, ErrTraversalUnsupported) {
				t.Fatalf("foldHop = %+v, %v; want ErrTraversalUnsupported", m, err)
			}
		})
	}
	if _, err := foldHop(TraversalHop{EntityType: "x"}, ReadQueryResult{AllowAll: true, Faces: []entity.Face{}}); !errors.Is(err, ErrTraversalDenied) {
		t.Fatalf("a read of no face: %v; want ErrTraversalDenied", err)
	}
}

// EndpointIDs lowers to the hop's Endpoints on the gated and the ungated path
// alike, on the first hop and on a chained one, and composes with the
// endpoint's read gate rather than replacing it. An empty or blank id set is
// refused: the store reads empty Endpoints as "any endpoint", so lowering it
// would widen a hop the caller meant to pin to one entity.
func TestTraversal_EndpointIDs(t *testing.T) {
	d, ctx := gateFixture(t, &Policy{
		Roles:       map[string]RoleDef{"reader": {Read: []string{"ticket", "user", "concept"}}},
		Assignments: map[string]string{"alice": "reader"},
	})
	gated := func(hop TraversalHop) (*store.RelationPredicate, error) {
		return requestFor(ctx, t, d, "alice").GateTraversal(ctx, "ticket", store.TrivialScope(), hop)
	}
	for _, lower := range []struct {
		name string
		fn   func(TraversalHop) (*store.RelationPredicate, error)
	}{{"gated", gated}, {"ungated", UngatedTraversal}} {
		t.Run(lower.name, func(t *testing.T) {
			got, err := lower.fn(TraversalHop{
				RelationTypes: []string{"owns"}, Incoming: true, EntityType: "user", EndpointIDs: []string{"alice"},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Endpoints) != 1 || got.Endpoints[0] != "alice" || got.EndpointMatch.EntityType != "user" {
				t.Fatalf("single hop: %+v", got)
			}

			got, err = lower.fn(TraversalHop{
				RelationTypes: []string{"caused-by"}, EntityType: "concept",
				Next: &TraversalHop{
					RelationTypes: []string{"owned-by"}, EntityType: "user", EndpointIDs: []string{"alice"},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Endpoints) != 0 {
				t.Fatalf("the first hop must stay unconstrained: %+v", got)
			}
			next := got.EndpointMatch.HasOutbound
			if next == nil || len(next.Endpoints) != 1 || next.Endpoints[0] != "alice" {
				t.Fatalf("chained hop: %+v", got.EndpointMatch)
			}

			if got, err := lower.fn(TraversalHop{RelationTypes: []string{"owns"}, EntityType: "user"}); err != nil ||
				got.Endpoints != nil {

				t.Fatalf("nil EndpointIDs must leave Endpoints nil: %v %+v", err, got)
			}

			for _, ids := range [][]string{{}, {""}, {"alice", ""}} {
				_, err := lower.fn(TraversalHop{RelationTypes: []string{"owns"}, EntityType: "user", EndpointIDs: ids})
				if err == nil {
					t.Errorf("EndpointIDs %q must be refused", ids)
				}
				_, err = lower.fn(TraversalHop{
					RelationTypes: []string{"caused-by"}, EntityType: "concept",
					Next: &TraversalHop{RelationTypes: []string{"owned-by"}, EntityType: "user", EndpointIDs: ids},
				})
				if err == nil {
					t.Errorf("chained EndpointIDs %q must be refused", ids)
				}
			}
		})
	}

	// A principal who may not read the endpoint type is still denied: naming
	// an id is no way around the row gate.
	d2, ctx2 := gateFixture(t, &Policy{
		Roles:       map[string]RoleDef{"reader": {Read: []string{"ticket"}}},
		Assignments: map[string]string{"bob": "reader"},
	})
	_, err := requestFor(ctx2, t, d2, "bob").GateTraversal(ctx2, "ticket", store.TrivialScope(), TraversalHop{
		RelationTypes: []string{"owns"}, Incoming: true, EntityType: "user", EndpointIDs: []string{"bob"},
	})
	if !errors.Is(err, ErrTraversalDenied) {
		t.Fatalf("want ErrTraversalDenied, got %v", err)
	}
}
