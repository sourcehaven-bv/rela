package affordances_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// Relation write union (BUG-826XOX). A role that declares no grant for a
// relation type gives what it gives held alone: create when it holds create
// on the source, remove when it holds delete, every meta key when it holds
// update. Only a global role lifts, because the relation write gate counts
// global roles only. Adding a role therefore never narrows a relation write.

// relUnionMeta declares a faceless ticket, a policy with two faces, and the
// relations the tests write: cites and links between tickets, refs from a
// policy, member-of for teams and watches to confer a role.
func relUnionMeta() *metamodel.Metamodel {
	return &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Properties: map[string]metamodel.PropertyDef{
				"status": {Type: metamodel.PropertyTypeEnum, Values: []string{"open", "done"}},
			}},
			"policy": {
				Properties: map[string]metamodel.PropertyDef{"body": {Type: metamodel.PropertyTypeString}},
				Faces:      map[string]metamodel.FaceDef{"draft": {}, "published": {}},
			},
			"person": {Properties: map[string]metamodel.PropertyDef{}},
			"team":   {Properties: map[string]metamodel.PropertyDef{}},
		},
		Relations: map[string]metamodel.RelationDef{
			"member-of": {From: []string{"person"}, To: []string{"team"}},
			"watches":   {From: []string{"person"}, To: []string{"ticket", "policy"}},
			"cites": {From: []string{"ticket"}, To: []string{"ticket"}, Properties: map[string]metamodel.PropertyDef{
				"note":   {Type: metamodel.PropertyTypeString},
				"reason": {Type: metamodel.PropertyTypeString},
			}},
			"links": {From: []string{"ticket"}, To: []string{"ticket"}},
			"refs": {From: []string{"policy"}, To: []string{"ticket"}, Properties: map[string]metamodel.PropertyDef{
				"note": {Type: metamodel.PropertyTypeString},
			}},
			"annotates": {
				From: []string{"policy"}, To: []string{"ticket"}, Scope: metamodel.ScopeContent,
				Properties: map[string]metamodel.PropertyDef{"note": {Type: metamodel.PropertyTypeString}},
			},
		},
	}
}

// relUnionPolicy: restrictor closes cites (no create, no remove, meta note
// only) and refs. The other roles declare no grant for cites, or one that
// fails on an open ticket, and differ in the verbs they hold. watcher is
// conferred by a watches edge; every other role is global through a team.
const relUnionPolicy = `
role_relations:
  watches:
    confers: watcher
relation_grants:
  links:
    create: create-links
roles:
  restrictor:
    read: [ticket, policy]
    create: [ticket, "policy@draft", "policy@published"]
    update: [ticket, "policy@draft", "policy@published"]
    delete: [ticket, "policy@draft", "policy@published"]
    relations:
      ticket:
        - relation: cites
          create: false
          remove: false
          fields:
            - field: note
        - relation: links
          create: false
      policy:
        - relation: refs
          create: false
          fields:
            - field: note
        - relation: annotates
          create: false
          fields:
            - field: note
  maker:
    read: [ticket]
    create: [ticket]
  deleter:
    read: [ticket]
    delete: [ticket]
  updater:
    read: [ticket]
    update: [ticket]
  linker:
    read: [ticket]
    create: [ticket]
    update: [ticket]
    delete: [ticket]
    relations:
      ticket:
        - relation: links
  doneonly:
    read: [ticket]
    create: [ticket]
    update: [ticket]
    delete: [ticket]
    relations:
      ticket:
        - relation: cites
          when: "entity.status == 'done'"
          fields:
            - field: note
  donemeta:
    read: [ticket]
    update: [ticket]
    relations:
      ticket:
        - relation: cites
          when: "entity.status == 'done'"
  reader:
    read: [ticket]
  watcher:
    read: [ticket]
    create: [ticket]
    update: [ticket]
    delete: [ticket]
  draftwriter:
    read: [policy]
    create: ["policy@draft"]
    update: ["policy@draft"]
  spawner:
    read: [ticket]
    permissions: [create-links]
`

// relUnionRoles is the role pool. relUnionConferred are the roles that reach
// the principal through a watches edge to the row. Three roles stay out of
// the pool on purpose. spawner and donemeta pin open cases that break
// monotonicity until they are settled (BUG-AW2HFB5, BUG-RFQ83LV).
// draftwriter holds no verb on a ticket.
var (
	relUnionRoles = []string{
		"restrictor", "maker", "deleter", "updater", "linker", "doneonly", "reader", "watcher",
	}
	relUnionConferred = map[string]bool{"watcher": true}
)

// relUnionVerbs is the oracle: the verbs each role holds on a ticket.
var relUnionVerbs = map[string][]acl.Verb{
	"restrictor": {acl.VerbCreate, acl.VerbUpdate, acl.VerbDelete},
	"maker":      {acl.VerbCreate},
	"deleter":    {acl.VerbDelete},
	"updater":    {acl.VerbUpdate},
	"linker":     {acl.VerbCreate, acl.VerbUpdate, acl.VerbDelete},
	"doneonly":   {acl.VerbCreate, acl.VerbUpdate, acl.VerbDelete},
	"watcher":    {acl.VerbCreate, acl.VerbUpdate, acl.VerbDelete},
}

// relUnionRows are the source rows: a ticket in each status and a policy on
// each face.
func relUnionRows() []*entity.Entity {
	var rows []*entity.Entity
	for _, status := range []string{"open", "done"} {
		e := entity.New("TKT-"+status, "ticket")
		e.SetString("status", status)
		rows = append(rows, e)
	}
	for _, face := range []entity.Face{"draft", "published"} {
		e := entity.New("POL-1", "policy")
		e.Face = face
		rows = append(rows, e)
	}
	return rows
}

// newRelUnionWorld builds the resolver over relUnionPolicy with one user per
// entry of users, holding the listed roles: global roles through the team
// g-<role>, conferred roles through a watches edge to every row.
func newRelUnionWorld(tb testing.TB, users map[string][]string) (*affordances.PolicyResolver, *acl.Declarative) {
	tb.Helper()
	return newRelUnionWorldWith(tb, "", users)
}

// newRelUnionWorldWith is newRelUnionWorld with extra top-level policy YAML.
func newRelUnionWorldWith(
	tb testing.TB, extra string, users map[string][]string,
) (*affordances.PolicyResolver, *acl.Declarative) {
	tb.Helper()
	var assignments strings.Builder
	roleNames := append(slices.Clone(relUnionRoles), "draftwriter", "spawner", "donemeta")
	for _, role := range roleNames {
		if !relUnionConferred[role] {
			fmt.Fprintf(&assignments, "  g-%s: %s\n", role, role)
		}
	}
	policy, err := acl.LoadPolicyBytes([]byte(relUnionPolicy + extra + "assignments:\n" + assignments.String()))
	if err != nil {
		tb.Fatalf("LoadPolicyBytes: %v", err)
	}
	ctx := context.Background()
	ms := memstore.New()
	create := func(e *entity.Entity) {
		if createErr := ms.CreateEntity(ctx, e); createErr != nil {
			tb.Fatalf("create %s: %v", e.ID, createErr)
		}
	}
	link := func(from, relType, to string) {
		if _, linkErr := ms.CreateRelation(ctx, entity.RelationKey{From: from, Type: relType, To: to}, nil); linkErr != nil {
			tb.Fatalf("link %s --%s--> %s: %v", from, relType, to, linkErr)
		}
	}
	var rowIDs []string
	for _, row := range relUnionRows() {
		create(row)
		if !slices.Contains(rowIDs, row.ID) {
			rowIDs = append(rowIDs, row.ID)
		}
	}
	for _, role := range roleNames {
		create(entity.New("g-"+role, "team"))
	}
	for user, roles := range users {
		create(entity.New(user, "person"))
		for _, role := range roles {
			if !relUnionConferred[role] {
				link(user, "member-of", "g-"+role)
				continue
			}
			for _, id := range rowIDs {
				link(user, "watches", id)
			}
		}
	}
	decl, err := acl.NewDeclarative(policy, aclstore.MustNewGraph(ms), ms)
	if err != nil {
		tb.Fatalf("NewDeclarative: %v", err)
	}
	resolver, err := affordances.New(relUnionMeta(), storeRelationLookup{ms}, decl)
	if err != nil {
		tb.Fatalf("affordances.New: %v", err)
	}
	return resolver, decl
}

// relAccess is what a verdict allows for one relation type.
type relAccess struct {
	create, remove, note, reason bool
}

func relAccessOf(v affordances.RelationVerdicts, relType string) relAccess {
	rv, restricted := v.Types[relType]
	if !restricted {
		return relAccess{create: true, remove: true, note: true, reason: true}
	}
	return relAccess{
		create: rv.Creatable, remove: rv.Removable,
		note: rv.MetaWritable("note"), reason: rv.MetaWritable("reason"),
	}
}

// TestRelationUnion_PerOperation pins each operation's verb and the roles
// that lift nothing: a grant whose when: fails, a role conferred on the row,
// a role with no write verb, and a role that writes a relation only through
// a relation_grants: permission.
//
// The donemeta rows pin a case the union does not settle: a grant whose
// when: fails and that names no meta fields leaves every meta key open when
// held alone, yet lifts nothing beside a role that closes meta. Whether such a
// when: should close meta for the role alone is an open policy question
// (BUG-RFQ83LV), so the behavior is pinned rather than changed here.
func TestRelationUnion_PerOperation(t *testing.T) {
	t.Parallel()
	all := relAccess{create: true, remove: true, note: true, reason: true}
	restricted := relAccess{note: true}
	tests := []struct {
		name  string
		roles []string
		row   string
		rel   string
		want  relAccess
	}{
		{"restrictor alone", []string{"restrictor"}, "TKT-open", "cites", restricted},
		{"maker alone keeps cites open", []string{"maker"}, "TKT-open", "cites", all},
		{"maker lifts create", []string{"restrictor", "maker"}, "TKT-open", "cites", relAccess{create: true, note: true}},
		{"deleter lifts remove", []string{"restrictor", "deleter"}, "TKT-open", "cites", relAccess{remove: true, note: true}},
		{"updater lifts meta", []string{"restrictor", "updater"}, "TKT-open", "cites", relAccess{note: true, reason: true}},
		{"block that omits cites lifts all", []string{"restrictor", "linker"}, "TKT-open", "cites", all},
		{"failing when lifts nothing", []string{"restrictor", "doneonly"}, "TKT-open", "cites", restricted},
		{"passing when grants its grant", []string{"restrictor", "doneonly"}, "TKT-done", "cites",
			relAccess{create: true, remove: true, note: true}},
		{"failing when without fields leaves meta open alone", []string{"donemeta"}, "TKT-open", "cites",
			relAccess{note: true, reason: true}},
		{"failing when without fields lifts no meta", []string{"restrictor", "donemeta"}, "TKT-open", "cites",
			restricted},
		{"reader lifts nothing", []string{"restrictor", "reader"}, "TKT-open", "cites", restricted},
		{"conferred role lifts nothing", []string{"restrictor", "watcher"}, "TKT-open", "cites", restricted},
		{"listing role grants links", []string{"restrictor", "linker"}, "TKT-open", "links", all},
		{"relation_grants holder lifts nothing (BUG-AW2HFB5)", []string{"restrictor", "spawner"}, "TKT-open", "links",
			relAccess{remove: true, note: true, reason: true}},
	}
	// The unconditional verdict evaluates no when:, so it counts no grant
	// that depends on one.
	unconditionalWant := map[string]relAccess{"passing when grants its grant": restricted}
	users := map[string][]string{}
	for i, tc := range tests {
		users[fmt.Sprintf("p%02d", i)] = tc.roles
	}
	r, decl := newRelUnionWorld(t, users)
	rows := map[string]*entity.Entity{}
	for _, row := range relUnionRows() {
		rows[row.ID+"@"+row.Face.String()] = row
	}
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := userCtx(t, decl, fmt.Sprintf("p%02d", i))
			row := rows[tc.row+"@"]
			for mode, v := range map[string]affordances.RelationVerdicts{
				"conditional":   r.RelationVerdicts(ctx, row),
				"unconditional": r.UnconditionalRelationVerdicts(ctx, row),
			} {
				want := tc.want
				if override, ok := unconditionalWant[tc.name]; ok && mode == "unconditional" {
					want = override
				}
				if got := relAccessOf(v, tc.rel); got != want {
					t.Errorf("%s: %s = %+v, want %+v", mode, tc.rel, got, want)
				}
			}
		})
	}
}

// TestRelationUnion_FacesFollowTheWriteGate pins the face rule. draftwriter
// creates and updates drafts only. The write gate asks for the verb on every
// face for an identity-scoped edge (refs) and on the edge's own face for a
// content-scoped one (annotates). So draftwriter lifts annotates on the draft
// row only, and refs nowhere. The unconditional verdict stands in for faces
// the caller cannot read, so it lifts neither.
func TestRelationUnion_FacesFollowTheWriteGate(t *testing.T) {
	t.Parallel()
	r, decl := newRelUnionWorld(t, map[string][]string{"dora": {"restrictor", "draftwriter"}})
	ctx := userCtx(t, decl, "dora")
	rows := map[entity.Face]*entity.Entity{}
	for _, row := range relUnionRows() {
		rows[row.Face] = row
	}
	lifted := relAccess{create: true, remove: true, note: true, reason: true}
	restricted := relAccess{remove: true, note: true}
	for _, tc := range []struct {
		name string
		v    affordances.RelationVerdicts
		rel  string
		want relAccess
	}{
		{"identity edge, draft row", r.RelationVerdicts(ctx, rows["draft"]), "refs", restricted},
		{"identity edge, published row", r.RelationVerdicts(ctx, rows["published"]), "refs", restricted},
		{"identity edge, unconditional", r.UnconditionalRelationVerdicts(ctx, rows["draft"]), "refs", restricted},
		{"content edge, draft row", r.RelationVerdicts(ctx, rows["draft"]), "annotates", lifted},
		{"content edge, published row", r.RelationVerdicts(ctx, rows["published"]), "annotates", restricted},
		{"content edge, unconditional", r.UnconditionalRelationVerdicts(ctx, rows["draft"]), "annotates", restricted},
	} {
		if got := relAccessOf(tc.v, tc.rel); got != tc.want {
			t.Errorf("%s: %s = %+v, want %+v", tc.name, tc.rel, got, tc.want)
		}
	}
}

// TestRelationUnion_Monotonic is MEAS-ROLE-UNION-MONOTONIC for relation
// writes: for every role set S drawn from relUnionRoles and every role added
// to it, each relation operation S may perform on a ticket the larger set may
// perform too, for conditional and unconditional verdicts. It also checks
// the upper bound: S may perform an operation only when some role in S may
// perform it alone, so combining roles never grants what none of them does.
//
// It compares effective access: the write gate's verb check, which counts
// global roles only, AND the verdict. Without the verb check a principal
// whose roles declare no grant would have every operation open by default,
// which grants nothing because the write gate refuses it.
func TestRelationUnion_Monotonic(t *testing.T) {
	t.Parallel()
	subsets := 1 << len(relUnionRoles)
	users := make(map[string][]string, subsets)
	for mask := range subsets {
		users[fmt.Sprintf("u%04d", mask)] = relUnionRolesOf(mask)
	}
	r, decl := newRelUnionWorld(t, users)
	for _, conditional := range []bool{true, false} {
		for _, row := range relUnionRows()[:2] {
			access := make([]map[string]bool, subsets)
			for mask := range subsets {
				ctx := userCtx(t, decl, fmt.Sprintf("u%04d", mask))
				v := r.RelationVerdicts(ctx, row)
				if !conditional {
					v = r.UnconditionalRelationVerdicts(ctx, row)
				}
				access[mask] = relEffectiveAccess(mask, v)
			}
			for small := range subsets {
				for i, role := range relUnionRoles {
					bit := 1 << i
					if small&bit != 0 {
						continue
					}
					for op := range access[small] {
						if !access[small|bit][op] {
							t.Errorf("conditional=%t %s: adding %s to %v removes %s",
								conditional, row.ID, role, relUnionRolesOf(small), op)
						}
					}
				}
			}
			for mask := range subsets {
				for op := range access[mask] {
					if !relSomeRoleAlone(access, mask, op) {
						t.Errorf("conditional=%t %s: %v may %s, but none of its roles may alone",
							conditional, row.ID, relUnionRolesOf(mask), op)
					}
				}
			}
		}
	}
}

// relSomeRoleAlone reports whether a role in mask may perform op alone.
func relSomeRoleAlone(access []map[string]bool, mask int, op string) bool {
	for i := range relUnionRoles {
		if bit := 1 << i; mask&bit != 0 && access[bit][op] {
			return true
		}
	}
	return false
}

// relEffectiveAccess is the set of "relation:operation" keys a principal
// holding the roles in mask may perform from a ticket.
func relEffectiveAccess(mask int, v affordances.RelationVerdicts) map[string]bool {
	holds := func(verb acl.Verb) bool {
		for _, role := range relUnionRolesOf(mask) {
			if !relUnionConferred[role] && slices.Contains(relUnionVerbs[role], verb) {
				return true
			}
		}
		return false
	}
	out := map[string]bool{}
	for _, rel := range []string{"cites", "links"} {
		a := relAccessOf(v, rel)
		for key, ok := range map[string]bool{
			"create":      a.create && holds(acl.VerbCreate),
			"remove":      a.remove && holds(acl.VerbDelete),
			"meta.note":   a.note && holds(acl.VerbUpdate),
			"meta.reason": a.reason && holds(acl.VerbUpdate),
		} {
			if ok {
				out[rel+":"+key] = true
			}
		}
	}
	return out
}

func relUnionRolesOf(mask int) []string {
	var out []string
	for i, role := range relUnionRoles {
		if mask&(1<<i) != 0 {
			out = append(out, role)
		}
	}
	return out
}

// TestRelationUnion_CeilingStopsLift pins that a lift honors the client
// ceiling. The app baseline drops create and delete on ticket, so maker and
// deleter hold no verb through an app client and lift nothing there. A
// ceiling never re-grants what a role restricts.
func TestRelationUnion_CeilingStopsLift(t *testing.T) {
	t.Parallel()
	const baseline = `
client_baselines:
  apps:
    applies_to: [app]
    deny_create: [ticket]
    deny_delete: [ticket]
`
	r, decl := newRelUnionWorldWith(t, baseline, map[string][]string{
		"mia": {"restrictor", "maker", "deleter"},
		"uli": {"restrictor", "updater"},
	})
	row := relUnionRows()[0]
	ctxFor := func(user, principalType string) context.Context {
		p := principal.VerifiedFrom(user, principal.ToolDataEntry, principal.Claims{PrincipalType: principalType})
		return acltest.Bind(principal.With(context.Background(), p), t, decl)
	}
	for _, tc := range []struct {
		name, user, principalType string
		want                      relAccess
	}{
		{"user client lifts create and remove", "mia", "user", relAccess{create: true, remove: true, note: true}},
		{"app client lifts nothing", "mia", "app", relAccess{note: true}},
		{"app client keeps the update lift", "uli", "app", relAccess{note: true, reason: true}},
	} {
		ctx := ctxFor(tc.user, tc.principalType)
		for mode, v := range map[string]affordances.RelationVerdicts{
			"conditional":   r.RelationVerdicts(ctx, row),
			"unconditional": r.UnconditionalRelationVerdicts(ctx, row),
		} {
			if got := relAccessOf(v, "cites"); got != tc.want {
				t.Errorf("%s %s: cites = %+v, want %+v", tc.name, mode, got, tc.want)
			}
		}
	}
}
