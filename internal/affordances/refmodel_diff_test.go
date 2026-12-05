package affordances_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/readtime"
	"github.com/Sourcehaven-BV/rela/internal/relresolve"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// TestReadGate_AgreesWithReferenceModel checks the read gate against a naive
// reference model written from docs/acl-overview.md: "How field blocks
// combine across roles", "Scoping a grant to a content state" and "A grant
// that expires". Change the model when those rules change.
//
// Each random scenario compares, per user and stored row, the model with
// PermitsReadFace, ReadQuery run through store.MatchingIDs, FieldVerdicts and
// SearchFieldScope. It found BUG-SBHCMLD.
//
// Covered: global roles through groups, role relations with `when:` edge
// conditions, conditional membership, partOf inheritance (cycles included,
// chains shorter than acl.DepthCap), `type@face` read grants and `visible:`
// blocks with an entity condition. Not covered: client ceilings, asserted
// roles, `related(...)` or `is_current_user` in `visible:`, writes, and the
// SQL backends (storetest.RunGraphDifferential covers the query shapes).

var (
	refToday  = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	refFaces  = []entity.Face{"draft", "published"}
	refFields = []string{"code", "secret", "status", "title"}
)

type refEdge struct {
	from, rel, to string
	props         map[string]any
}

type refCond string

const (
	condNone refCond = ""
	condDate refCond = "date"
	condEq   refCond = "eq"
)

type refVisible struct {
	field    string
	whenOpen bool
}

type refRole struct {
	read    []string
	visible map[string][]refVisible // nil map entry: no block for the type
}

type refRow struct {
	id, typ string
	face    entity.Face
	status  string
}

type refScenario struct {
	types       map[string]string // id -> type
	rows        []refRow
	edges       []refEdge
	roles       map[string]refRole
	assignments map[string]string
	relConfers  map[string]string
	relCond     map[string]refCond
	memberCond  refCond
}

func (c refCond) holds(props map[string]any) bool {
	switch c {
	case condDate:
		s, ok := props["until"].(string)
		if !ok {
			return false
		}
		d, err := time.Parse("2006-01-02", s)
		return err == nil && !d.Before(refToday.Truncate(24*time.Hour))
	case condEq:
		s, ok := props["level"].(string)
		return ok && s == "hi"
	case condNone:
	}
	return true
}

func (c refCond) grant() (string, *acl.GrantCondition) {
	switch c {
	case condDate:
		return "edge.until >= today()", &acl.GrantCondition{Terms: []acl.GrantTerm{
			{Property: "until", Op: acl.GrantGE, Operand: acl.OperandToday, Date: true}}}
	case condEq:
		return "edge.level == 'hi'", &acl.GrantCondition{Terms: []acl.GrantTerm{
			{Property: "level", Op: acl.GrantEq, Operand: acl.OperandLiteral, Literal: "hi"}}}
	case condNone:
	}
	return "", nil
}

func (s *refScenario) reach(start, rel string, cond refCond) map[string]bool {
	seen := map[string]bool{start: true}
	queue := []string{start}
	for len(queue) > 0 {
		x := queue[0]
		queue = queue[1:]
		for _, e := range s.edges {
			if e.from == x && e.rel == rel && cond.holds(e.props) && !seen[e.to] {
				seen[e.to] = true
				queue = append(queue, e.to)
			}
		}
	}
	return seen
}

// rolesOn is every role the user holds on id: global roles of the user and
// its groups, plus roles conferred by an edge from them to id or an ancestor.
func (s *refScenario) rolesOn(user, id string) map[string]bool {
	members := s.reach(user, "member-of", s.memberCond)
	anc := s.reach(id, "partOf", condNone)
	out := map[string]bool{}
	for m := range members {
		if r, ok := s.assignments[m]; ok {
			out[r] = true
		}
	}
	for _, e := range s.edges {
		role, ok := s.relConfers[e.rel]
		if ok && members[e.from] && anc[e.to] && s.relCond[e.rel].holds(e.props) {
			out[role] = true
		}
	}
	return out
}

func (r refRole) reads(typ string, face entity.Face) bool {
	return slices.Contains(r.read, typ) || slices.Contains(r.read, "*") ||
		(face != "" && slices.Contains(r.read, typ+"@"+face.String()))
}

func (s *refScenario) refReadsRow(user string, row refRow) bool {
	for r := range s.rolesOn(user, row.id) {
		if s.roles[r].reads(row.typ, row.face) {
			return true
		}
	}
	return false
}

// refHidden applies the union rule: with no declaring role every field shows;
// otherwise a field shows when a declaring role lists it (its when holding)
// or a role without a block reads the row's type and face.
func (s *refScenario) refHidden(user string, row refRow) []string {
	roles := s.rolesOn(user, row.id)
	declares := false
	for r := range roles {
		if _, ok := s.roles[r].visible[row.typ]; ok {
			declares = true
		}
	}
	if !declares {
		return nil
	}
	var hidden []string
	for _, f := range refFields {
		shown := false
		for r := range roles {
			role := s.roles[r]
			block, ok := role.visible[row.typ]
			if !ok {
				shown = shown || role.reads(row.typ, row.face)
				continue
			}
			for _, g := range block {
				if g.field == f && (!g.whenOpen || row.status == "open") {
					shown = true
				}
			}
		}
		if !shown {
			hidden = append(hidden, f)
		}
	}
	return hidden
}

func randScenario(rng *rand.Rand) *refScenario {
	s := &refScenario{
		types:       map[string]string{},
		roles:       map[string]refRole{},
		assignments: map[string]string{},
		relConfers:  map[string]string{},
		relCond:     map[string]refCond{},
	}
	for _, id := range []string{"u0", "u1", "u2"} {
		s.types[id] = "user"
	}
	for _, id := range []string{"g0", "g1"} {
		s.types[id] = "group"
	}
	status := func() string { return []string{"open", "done"}[rng.IntN(2)] }
	for i := range 4 {
		id := fmt.Sprintf("F%d", i)
		s.types[id] = "folder"
		s.rows = append(s.rows, refRow{id, "folder", "", status()})
	}
	for i := range 3 {
		id := fmt.Sprintf("D%d", i)
		s.types[id] = "doc"
		s.rows = append(s.rows, refRow{id, "doc", "", status()})
	}
	for i := range 3 {
		id := fmt.Sprintf("P%d", i)
		s.types[id] = "page"
		for _, f := range refFaces {
			if rng.IntN(3) > 0 || f == "published" {
				s.rows = append(s.rows, refRow{id, "page", f, status()})
			}
		}
	}

	grants := []string{"doc", "folder", "page", "page@draft", "page@published", "*"}
	roleNames := []string{"r0", "r1", "r2", "r3"}
	for _, r := range roleNames {
		role := refRole{visible: map[string][]refVisible{}}
		for _, g := range grants {
			if rng.IntN(3) == 0 {
				role.read = append(role.read, g)
			}
		}
		for _, typ := range []string{"doc", "page"} {
			if rng.IntN(2) != 0 {
				continue
			}
			var block []refVisible
			for _, f := range refFields {
				if rng.IntN(3) == 0 {
					block = append(block, refVisible{f, rng.IntN(2) == 0})
				}
			}
			role.visible[typ] = block
		}
		s.roles[r] = role
	}
	for _, who := range []string{"u0", "u1", "u2", "g0", "g1"} {
		if rng.IntN(3) == 0 {
			s.assignments[who] = roleNames[rng.IntN(len(roleNames))]
		}
	}
	conds := []refCond{condNone, condNone, condDate, condEq}
	for _, rel := range []string{"owns", "reviews"} {
		s.relConfers[rel] = roleNames[rng.IntN(len(roleNames))]
		s.relCond[rel] = conds[rng.IntN(len(conds))]
	}
	s.memberCond = conds[rng.IntN(len(conds))]

	props := func() map[string]any {
		return []map[string]any{
			nil, {"until": "2026-12-31"}, {"until": "2026-01-01"}, {"until": "2026-06-15"},
			{"level": "hi"}, {"level": "lo", "until": "not-a-date"},
		}[rng.IntN(6)]
	}
	seen := map[string]bool{}
	add := func(e refEdge) {
		k := e.from + "|" + e.rel + "|" + e.to
		if e.from != e.to && !seen[k] {
			seen[k] = true
			s.edges = append(s.edges, e)
		}
	}
	principals := []string{"u0", "u1", "u2", "g0", "g1"}
	folders := []string{"F0", "F1", "F2", "F3"}
	targets := append(slices.Clone(folders), "D0", "D1", "D2", "P0", "P1", "P2")
	for range 2 + rng.IntN(4) {
		add(refEdge{principals[rng.IntN(5)], "member-of", []string{"g0", "g1"}[rng.IntN(2)], props()})
	}
	for range 3 + rng.IntN(6) {
		rel := []string{"owns", "reviews"}[rng.IntN(2)]
		add(refEdge{principals[rng.IntN(5)], rel, targets[rng.IntN(len(targets))], props()})
	}
	for range 3 + rng.IntN(6) {
		add(refEdge{targets[rng.IntN(len(targets))], "partOf", folders[rng.IntN(len(folders))], nil})
	}
	return s
}

type refWorld struct {
	ms       *memstore.MemStore
	decl     *acl.Declarative
	resolver *affordances.PolicyResolver
	rows     map[refRow]*entity.Entity
}

func (s *refScenario) build(t *testing.T) refWorld {
	t.Helper()
	ctx := context.Background()
	fieldProps := map[string]metamodel.PropertyDef{
		"title":  {Type: metamodel.PropertyTypeString},
		"status": {Type: metamodel.PropertyTypeEnum, Values: []string{"open", "done"}},
		"secret": {Type: metamodel.PropertyTypeString},
		"code":   {Type: metamodel.PropertyTypeString},
	}
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"user": {}, "group": {},
			"folder": {Properties: fieldProps},
			"doc":    {Properties: fieldProps},
			"page": {Properties: fieldProps, Faces: map[string]metamodel.FaceDef{
				"draft": {}, "published": {},
			}},
		},
		Relations: map[string]metamodel.RelationDef{
			"member-of": {From: []string{"user", "group"}, To: []string{"group"}},
			"owns":      {From: []string{"user", "group"}, To: []string{"folder", "doc", "page"}},
			"reviews":   {From: []string{"user", "group"}, To: []string{"folder", "doc", "page"}},
			"partOf":    {From: []string{"folder", "doc", "page"}, To: []string{"folder"}},
		},
	}
	ms := memstore.New()
	for id, typ := range s.types {
		if typ == "user" || typ == "group" {
			mustCreateEntity(t, ms, id, typ)
		}
	}
	rows := map[refRow]*entity.Entity{}
	for _, r := range s.rows {
		e := entity.New(r.id, r.typ)
		e.Face = r.face
		e.SetString("title", "t "+r.id)
		e.SetString("status", r.status)
		e.SetString("secret", "s "+r.id)
		e.SetString("code", "c "+r.id)
		mustCreate(t, ms, e)
		rows[r] = e
	}
	for _, e := range s.edges {
		var data *store.RelationData
		if e.props != nil {
			data = &store.RelationData{Properties: e.props}
		}
		if _, err := ms.CreateRelation(ctx, entity.RelationKey{From: e.from, Type: e.rel, To: e.to}, data); err != nil {
			t.Fatal(err)
		}
	}
	p := &acl.Policy{
		Roles:               map[string]acl.RoleDef{},
		Assignments:         s.assignments,
		RoleRelations:       map[string]acl.RoleRelationDef{},
		InheritRolesThrough: []string{"partOf"},
	}
	for name, r := range s.roles {
		def := acl.RoleDef{Read: r.read, Visible: map[string][]acl.FieldGrant{}}
		for typ, block := range r.visible {
			grants := []acl.FieldGrant{}
			for _, g := range block {
				fg := acl.FieldGrant{Field: g.field}
				if g.whenOpen {
					fg.When = "entity.status == 'open'"
				}
				grants = append(grants, fg)
			}
			def.Visible[typ] = grants
		}
		p.Roles[name] = def
	}
	for rel, role := range s.relConfers {
		def := acl.RoleRelationDef{Confers: role}
		if when, c := s.relCond[rel].grant(); c != nil {
			def.RequiresPermission, def.When, def.Condition = "delegate", when, c
		}
		p.RoleRelations[rel] = def
	}
	if when, c := s.memberCond.grant(); c != nil {
		p.RoleRelations["member-of"] = acl.RoleRelationDef{RequiresPermission: "delegate", When: when, Condition: c}
	}
	decl, err := acl.NewDeclarative(p, aclstore.MustNewGraph(ms), ms)
	if err != nil {
		t.Fatalf("NewDeclarative: %v", err)
	}
	binder, err := relresolve.NewStoreBinder(meta, relresolve.Ungated, ms)
	if err != nil {
		t.Fatalf("NewStoreBinder: %v", err)
	}
	resolver, err := affordances.New(meta, storeRelationLookup{ms}, decl, affordances.WithTraversals(binder))
	if err != nil {
		t.Fatalf("affordances.New: %v\n%s", err, s)
	}
	return refWorld{ms: ms, decl: decl, resolver: resolver, rows: rows}
}

func (s *refScenario) String() string {
	var b strings.Builder
	for _, name := range []string{"r0", "r1", "r2", "r3"} {
		fmt.Fprintf(&b, "%s read=%v visible=%v\n", name, s.roles[name].read, s.roles[name].visible)
	}
	fmt.Fprintf(&b, "assignments=%v confers=%v conds=%v memberCond=%q\nrows=%v\nedges:\n",
		s.assignments, s.relConfers, s.relCond, s.memberCond, s.rows)
	for _, e := range s.edges {
		fmt.Fprintf(&b, "  %s --%s%v--> %s\n", e.from, e.rel, e.props, e.to)
	}
	return b.String()
}

// listReads answers the list path for one row: ReadQuery lowered to a store
// query under a world that serves only the row's face.
func listReads(ctx context.Context, t *testing.T, w refWorld, req *acl.Request, row refRow) bool {
	t.Helper()
	rq := req.ReadQuery(ctx, row.typ)
	inFaces := rq.Faces == nil || slices.Contains(rq.Faces, row.face)
	switch {
	case rq.DenyAll:
		return false
	case rq.AllowAll:
		return inFaces
	}
	q := *rq.Query
	q.FaceIn = rq.Faces
	q.Faces = store.AllFaces()
	if row.face != "" {
		q.Faces = store.InWorld(store.NewWorldScope(map[string]store.TypeResolution{
			row.typ: {Chain: []entity.Face{row.face}, Fallback: store.FallbackExclude},
		}))
	}
	m, err := store.MatchingIDs(ctx, w.ms, q, []string{row.id})
	if err != nil {
		t.Fatal(err)
	}
	return m[row.id]
}

func scopeHiddenIn(ctx context.Context, t *testing.T, ms *memstore.MemStore, scope *search.FieldScope, row *entity.Entity) []string {
	t.Helper()
	if scope == nil {
		return nil
	}
	var out []string
	for _, f := range scope.Gated {
		visible := false
		for _, g := range scope.Grants {
			if !slices.Contains(g.Fields, f) {
				continue
			}
			if g.When == nil {
				visible = true
				break
			}
			q := *g.When
			q.Faces = store.AllFaces()
			m, err := ms.MatchingFaces(ctx, q, []string{row.ID})
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(m[row.ID], row.Face) {
				visible = true
				break
			}
		}
		if !visible {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out
}

// refSeeds returns the scenario seeds to run: REFMODEL_SEED reruns one
// failing seed, otherwise seeds 0 to 1499.
func refSeeds(t *testing.T) []uint64 {
	t.Helper()
	if v := os.Getenv("REFMODEL_SEED"); v != "" {
		seed, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			t.Fatalf("REFMODEL_SEED=%q: %v", v, err)
		}
		return []uint64{seed}
	}
	seeds := make([]uint64, 1500)
	for i := range seeds {
		seeds[i] = uint64(i)
	}
	return seeds
}

func TestReadGate_AgreesWithReferenceModel(t *testing.T) {
	seeds := refSeeds(t)
	fails := 0
	report := func(format string, args ...any) {
		fails++
		if fails <= 6 {
			t.Errorf(format, args...)
		}
	}
	for _, seed := range seeds {
		s := randScenario(rand.New(rand.NewPCG(seed, 0x5eed)))
		w := s.build(t)
		for _, user := range []string{"u0", "u1", "u2"} {
			p := principal.Principal{User: user, Tool: principal.ToolDataEntry}
			base := readtime.With(principal.With(context.Background(), p), refToday)
			req, err := w.decl.ForIdentity(acltest.IdentityFor(base, t, w.decl, p))
			if err != nil {
				t.Fatal(err)
			}
			ctx := acl.WithRequest(base, req)
			scopes := map[string]*search.FieldScope{}
			for _, typ := range []string{"doc", "page"} {
				if scopes[typ], err = w.resolver.SearchFieldScope(ctx, typ); err != nil {
					t.Fatal(err)
				}
			}
			for _, row := range s.rows {
				want := s.refReadsRow(user, row)
				single, err := req.PermitsReadFace(ctx, row.typ, row.id, row.face)
				if err != nil {
					t.Fatal(err)
				}
				listed := listReads(ctx, t, w, req, row)
				if single != want || listed != want {
					report("seed %d %s %s@%s row: ref=%v PermitsReadFace=%v ReadQuery=%v\n%s",
						seed, user, row.id, row.face, want, single, listed, s)
					continue
				}
				if !want || row.typ == "folder" {
					continue
				}
				e := w.rows[row]
				wantHidden := s.refHidden(user, row)
				gotVerdict := hiddenFields(w.resolver.FieldVerdicts(ctx, e))
				gotScope := scopeHiddenIn(ctx, t, w.ms, scopes[row.typ], e)
				if !slices.Equal(wantHidden, gotVerdict) || !slices.Equal(wantHidden, gotScope) {
					report("seed %d %s %s@%s (%s) fields: ref hides %v, FieldVerdicts %v, SearchFieldScope %v\n%s",
						seed, user, row.id, row.face, row.status, wantHidden, gotVerdict, gotScope, s)
				}
			}
		}
	}
	if fails > 0 {
		t.Errorf("%d disagreements over %d scenarios; rerun one with REFMODEL_SEED=<seed>", fails, len(seeds))
	}
}
