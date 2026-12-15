package acl

import (
	"context"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// ReadQueryResult is the response from Request.ReadQuery. Exactly one
// of (AllowAll, DenyAll, Query) is meaningful:
//
//	AllowAll → caller runs an unfiltered list of EntityType.
//	DenyAll  → caller returns an empty list of EntityType.
//	Query    → caller runs the composed store.GraphQuery to filter.
type ReadQueryResult struct {
	AllowAll bool
	DenyAll  bool
	Query    *store.GraphQuery

	// Faces narrows the result to these content states. Nil means EVERY
	// face — the meaning for an unfaced project, for a `read: ["*"]`
	// wildcard, and for every pre-faces acl.yaml, so those paths push no
	// predicate down at all (TKT-O7R2A1).
	//
	// It rides HERE rather than only on Query because the AllowAll branch
	// never builds a Query: listPushdown short-circuits it straight to
	// ListEntities. A face set carried only on Query would therefore filter
	// nothing for exactly the most privileged principals — the same
	// list/single-entity divergence GraphQuery.Faces's doc warns about.
	//
	// The UNION across granting roles, not the intersection: grants are
	// additive (DEC-RG878), so holding two roles reads what either allows.
	Faces []entity.Face

	everyRowFaces []entity.Face
}

// ReadsEveryRow reports whether the principal reads every row of the type on
// face, whatever edges the rows have: an AllowAll result covering face, or a
// face a global role reads inside a Query that adds conferred faces
// (BUG-SBHCMLD). Callers that need "a global grant covers this face" ask
// this, not AllowAll.
func (r ReadQueryResult) ReadsEveryRow(face entity.Face) bool {
	if r.AllowAll {
		return r.Faces == nil || slices.Contains(r.Faces, face)
	}
	return slices.Contains(r.everyRowFaces, face)
}

// readQuery composes a ReadQueryResult. AllowAll when a global role reads
// every face of entityType, or reads some faces and no conferred role adds
// one. When conferred roles add faces to a face-scoped global grant, see
// globalFacesRead. Otherwise a GraphQuery matching entities reachable via
// the role-relations whose conferred role reads the type. DenyAll when no
// role grants any kind of read.
func (r *Request) readQuery(ctx context.Context, entityType string) ReadQueryResult {
	// A flow run is read through its subject. Only the engine names the
	// type in a global read grant; everyone else gets the subject gate.
	if entityType == entity.FlowRunType && !holdsGlobalRead(r, entityType) {
		return flowRunReadQuery(ctx, r)
	}
	// A client ceiling that denies reads of this type short-circuits every
	// grant path below. Checked first because the ceiling can only ever remove:
	// if it says no, no role — global, conferred or inherited — can say yes.
	// This also closes the wildcard gap roleFor cannot express in a plain list
	// (a role holding `read: ["*"]` under `deny_read: [person]` keeps its
	// wildcard; see filterTypes).
	if !r.ceiling.permitsRead(entityType) {
		return ReadQueryResult{DenyAll: true}
	}

	globals := r.Globals()
	var (
		anyGlobal   bool
		globalFaces []entity.Face
		globalAll   bool
	)
	for _, a := range globals.Attributions {
		role, ok := r.roleFor(a.Role)
		// coverage-ignore: defensive: globals.Attributions only carries roles Declarative.globalRoles already
		// confirmed defined in policy.Roles, so ok is always true here
		if !ok {
			continue
		}
		if !roleGrantsRead(role, entityType) {
			continue
		}
		anyGlobal = true
		fs, all := roleReadFaces(role, entityType)
		if all {
			globalAll = true
		}
		globalFaces = append(globalFaces, fs...)
	}
	if anyGlobal && globalAll {
		return ReadQueryResult{AllowAll: true}
	}

	conferring, facesByRel, allByRel, faceUnion, allFaces := readConferring(r, entityType)
	if rows := conditionalReadBranches(r, globals, entityType); len(rows) > 0 {
		branches := conferredBranches(r, globals.Members, conferring, facesByRel, allByRel)
		return conditionalRead(entityType, dedupeFaces(globalFaces), append(branches, rows...))
	}
	if anyGlobal {
		return globalFacesRead(r, globals.Members, entityType, dedupeFaces(globalFaces),
			conferring, facesByRel, allByRel, faceUnion, allFaces)
	}
	if len(conferring) == 0 {
		return ReadQueryResult{DenyAll: true}
	}

	// Faces is deliberately left ZERO here, and that is CORRECT rather
	// than a gap: the executor stamps a face selection onto a copy of this
	// template (internal/visibility's listPushdown copies it from the
	// EntityQuery it was given; the bare-id gates stamp their own).
	//
	// internal/acl structurally cannot resolve a world itself — arch-lint
	// forbids it from importing internal/metamodel, and a WorldScope is
	// compiled from the metamodel. So the scope belongs to the layer
	// above, which is why this composer emits a world-free query and the
	// wiring seam stamps it.
	//
	// Do NOT "fix" this by giving internal/acl a metamodel dependency:
	// that breaks the boundary keeping ACL evaluable without a schema.
	// And do NOT drop the copy at listPushdown — pushdown reaches past
	// every decorator to the raw store, so without it a world-scoped
	// list silently degrades to the default world for exactly the
	// ACL-gated principals (RR-GQWRLD).
	//
	// The endpoints are the principal's group-member set, already expanded
	// by walkMembers over the *configured* membership relation
	// (Policy.membershipRelation). This is the deliberate seam: group
	// expansion happens once, upstream, so this read path inherits the
	// configured relation for free. Do NOT add the membership relation
	// here as another RelationPredicate: that would re-hardcode
	// "member-of" and bypass the single accessor guard (TKT-Z8A62F).
	//
	// Fail closed on an empty member set. conferredEdge refuses one,
	// because empty Endpoints means "any endpoint" to store.GraphQuery and
	// would degrade this gate from "reachable from ME" to "reachable from
	// ANYONE". Today the membership walk only returns empty for an
	// unstamped principal, which the IdentityResolver already rejects; the
	// check here keeps the gate safe without that validation.
	inbound, ok := conferredEdge(r.d.policy, globals.Members, conferring)
	if !ok {
		return ReadQueryResult{DenyAll: true}
	}
	// SkipUnreadable: the answer is an allowlist, so a row whose file has
	// merge conflicts is hidden rather than failing every list of the type
	// (BUG-HTSW37Q).
	// A conditional relation type (TKT-TKSCSBT) restricts its edges by
	// their own properties. With one conferring type the condition goes on
	// the predicate itself. With several, the union stays unconditioned (a
	// superset) and each type gets a branch carrying its own condition.
	if len(conferring) == 1 {
		inbound.EdgeProps, _ = r.conds.edge(conferring[0])
	}
	conditional := len(conferring) > 1 && slices.ContainsFunc(conferring, r.conds.conditional)
	q := &store.GraphQuery{EntityType: entityType, HasInbound: inbound, SkipUnreadable: true}
	if allFaces && sameFacesEverywhere(conferring, facesByRel, allByRel) && !conditional {
		// Every conferring role reads every face: the union IS each role's
		// grant, so the single predicate is exact and no branches are needed.
		return ReadQueryResult{Query: q}
	}
	// The roles disagree on faces, so the query says which faces each
	// RELATION grants. HasInbound stays as the union (a backend that ignores
	// Any narrows at least to the reachable set; the conformance suite pins
	// that none does), and Faces stays the union for the AllowAll-shaped
	// consumers that never see a query.
	q.Any = conferredBranches(r, globals.Members, conferring, facesByRel, allByRel)
	if allFaces {
		return ReadQueryResult{Query: q}
	}
	return ReadQueryResult{Query: q, Faces: dedupeFaces(faceUnion)}
}

// conditionalReadBranches returns one branch per conditional `read:` entry of
// entityType that a role of the principal holds (TKT-3X3P163): the rows that
// meet the condition, and for a conferred role also the role's own edge. The
// store judges each branch on the candidate row itself, so the list, the
// count, the search and the single read all agree.
func conditionalReadBranches(r *Request, globals GlobalRoles, entityType string) []store.GraphBranch {
	conds := r.rowConds[entityType]
	if len(conds) == 0 {
		return nil
	}
	var out []store.GraphBranch
	add := func(role RoleDef, edge *store.RelationPredicate) {
		for _, g := range role.rowsFor(VerbRead, entityType) {
			cond := conds[g.When]
			if !cond.ok || len(cond.preds) == 0 {
				continue
			}
			br := store.GraphBranch{HasInbound: edge, Props: cond.preds}
			if _, face, named, _ := parseStateGrant(g.Entry); named {
				br.FaceIn = []entity.Face{face}
			}
			out = append(out, br)
		}
	}
	for _, a := range globals.Attributions {
		if role, ok := r.roleFor(a.Role); ok {
			add(role, nil)
		}
	}
	for _, relType := range slices.Sorted(maps.Keys(r.d.policy.RoleRelations)) {
		role, ok := r.roleFor(r.d.policy.RoleRelations[relType].Confers)
		if !ok || !role.ReadsConditionally(entityType) {
			continue
		}
		props, live := r.conds.edge(relType)
		edge, reachable := conferredEdge(r.d.policy, globals.Members, []string{relType})
		if !live || !reachable {
			continue
		}
		edge.EdgeProps = props
		add(role, edge)
	}
	return out
}

// conditionalRead composes the read when some branch carries a condition on
// the row. everyRow is the faces a global role reads on every row.
func conditionalRead(entityType string, everyRow []entity.Face, branches []store.GraphBranch) ReadQueryResult {
	if len(everyRow) > 0 {
		branches = append([]store.GraphBranch{{FaceIn: everyRow}}, branches...)
	}
	out := ReadQueryResult{
		Query:         &store.GraphQuery{EntityType: entityType, SkipUnreadable: true, Any: branches},
		everyRowFaces: everyRow,
	}
	var union []entity.Face
	for _, b := range branches {
		if len(b.FaceIn) == 0 {
			return out
		}
		union = append(union, b.FaceIn...)
	}
	out.Faces = dedupeFaces(union)
	return out
}

// conferredBranches returns one [store.GraphBranch] per conferring relation:
// its edge from members, its own `when:` condition, and the faces its role
// grants. A relation with no edge (an empty members set) gets no branch, so
// the result fails closed rather than granting its faces on every row.
func conferredBranches(r *Request,
	members, conferring []string, facesByRel map[string][]entity.Face, allByRel map[string]bool,
) []store.GraphBranch {
	branches := make([]store.GraphBranch, 0, len(conferring))
	for _, relType := range conferring {
		edge, ok := conferredEdge(r.d.policy, members, []string{relType})
		if !ok {
			continue
		}
		edge.EdgeProps, _ = r.conds.edge(relType)
		br := store.GraphBranch{HasInbound: edge}
		if !allByRel[relType] {
			br.FaceIn = facesByRel[relType]
		}
		branches = append(branches, br)
	}
	return branches
}

// namedFacesOnSomeRow reports whether some row is readable only on named
// faces: the type-level Faces, a global face grant, or a branch's FaceIn.
func (r ReadQueryResult) namedFacesOnSomeRow() bool {
	if len(r.Faces) > 0 || len(r.everyRowFaces) > 0 {
		return true
	}
	if r.Query == nil {
		return false
	}
	return slices.ContainsFunc(r.Query.Any, func(b store.GraphBranch) bool { return len(b.FaceIn) > 0 })
}

// globalFacesRead composes the read when global roles read only globalFaces
// of the type. Grants add up (DEC-RG878, BUG-SBHCMLD): a conferred role that
// reads another face still grants it on the rows its edge reaches. The query
// is a face-only branch for globalFaces OR one branch per conferring
// relation. It stays the AllowAll shortcut when no conferred role adds a face.
// The face-only branch cannot ride in a top-level HasInbound, so this path
// relies on every backend honoring Any, which the store conformance pins.
func globalFacesRead(r *Request, members []string,
	entityType string, globalFaces []entity.Face, conferring []string, facesByRel map[string][]entity.Face,
	allByRel map[string]bool, conferredFaces []entity.Face, conferredAll bool,
) ReadQueryResult {
	shortcut := ReadQueryResult{AllowAll: true, Faces: globalFaces}
	addsFace := conferredAll || slices.ContainsFunc(conferredFaces, func(f entity.Face) bool {
		return !slices.Contains(globalFaces, f)
	})
	if len(conferring) == 0 || !addsFace {
		return shortcut
	}
	if _, ok := conferredEdge(r.d.policy, members, conferring); !ok {
		return shortcut
	}
	q := &store.GraphQuery{EntityType: entityType, SkipUnreadable: true}
	q.Any = append([]store.GraphBranch{{FaceIn: globalFaces}},
		conferredBranches(r, members, conferring, facesByRel, allByRel)...)
	if conferredAll {
		return ReadQueryResult{Query: q, everyRowFaces: globalFaces}
	}
	return ReadQueryResult{
		Query: q, Faces: dedupeFaces(append(slices.Clone(globalFaces), conferredFaces...)), everyRowFaces: globalFaces,
	}
}

// readConferring returns the role relations whose conferred role reads
// entityType and whose edges can count at this request's read time, sorted,
// with the faces each one grants and their union.
func readConferring(r *Request, entityType string) (
	conferring []string, facesByRel map[string][]entity.Face, allByRel map[string]bool,
	faceUnion []entity.Face, allFaces bool,
) {
	// Per conferring relation: the faces ITS role grants (nil = every face).
	// The union over all conferring roles is what the type-level Faces and
	// FaceIn carry; the per-relation sets become GraphQuery.Any branches in
	// readQuery, because a principal who reaches an entity through ONE relation
	// holds that relation's role and no other — a union would launder the
	// owner's draft grant through the reviewer's edge.
	facesByRel = map[string][]entity.Face{}
	allByRel = map[string]bool{}
	// The face union is recomputed over the CONFERRING roles, not inherited
	// from the global grants: a role conferred by a relation grants what
	// IT declares, and the caller found no global read. Reusing a global
	// union here would grant faces from roles the principal does not hold on
	// this path.
	for relType, def := range r.d.policy.RoleRelations {
		role, ok := r.roleFor(def.Confers)
		if !ok {
			continue
		}
		if !roleGrantsRead(role, entityType) {
			continue
		}
		if _, live := r.conds.edge(relType); !live {
			// Conditional, and no edge can satisfy it at this read time.
			continue
		}
		conferring = append(conferring, relType)
		fs, all := roleReadFaces(role, entityType)
		if all {
			allFaces = true
		}
		faceUnion = append(faceUnion, fs...)
		facesByRel[relType] = dedupeFaces(fs)
		allByRel[relType] = all
	}
	slices.Sort(conferring)
	return conferring, facesByRel, allByRel, faceUnion, allFaces
}

// sameFacesEverywhere reports whether every conferring relation grants every
// face — the only case in which the union predicate is exact on its own.
func sameFacesEverywhere(conferring []string, _ map[string][]entity.Face, allByRel map[string]bool) bool {
	for _, rel := range conferring {
		if !allByRel[rel] {
			return false
		}
	}
	return true
}

// roleGrantsRead reports whether `role.Read` covers `target` — exact
// match or wildcard `"*"`.
func roleGrantsRead(role RoleDef, target string) bool {
	for _, t := range role.Read {
		if coversType(t, target) {
			return true
		}
		// A face-scoped grant grants its TYPE for the purpose of this
		// predicate: `read: [policy@published]` means the role reads
		// policies, and WHICH faces is answered separately by
		// roleReadFaces. Without this a face grant alone would compose
		// no query at all and the role would read nothing (TKT-O7R2A1).
		if typ, _, isState, err := parseStateGrant(t); err == nil && isState && typ == target {
			return true
		}
	}
	return false
}

// roleReadFaces returns the faces of target this role may read, or nil
// meaning EVERY face (TKT-O7R2A1).
//
// # A bare type grant reads EVERY face, unlike the write side
//
// `read: [policy]` grants every face; only an explicit `read: [policy@nl]`
// narrows. That is the opposite of `update: [policy]`, which grants the default
// face alone, and the asymmetry is deliberate.
//
// Fail-closed was tried first and is WRONG here, for a reason worlds make
// concrete: a bare grant would mean "the default face only", but a world
// resolves each entity to whichever face its chain selects — commonly
// `published`, never the default. So a bare grant under a world would read
// NOTHING, not "less". Every existing world deployment goes dark, which is not
// a clear-and-easy-to-fix denial but a total outage. The parity test
// (TestWorldListGetParity_ACLGatedPrincipal) demonstrates it directly.
//
// The write side has no such interaction: writes address a face by id and never
// pass through a world, so narrowing a bare write grant to the default face
// costs an operator one explicit grant rather than all access.
//
// # What this still buys
//
// The leak it closes is the one an operator actually reaches for: naming
// `read: [policy@published]` now means that face and no other, so a reader can
// be given the published text without the draft. Before this, no grant could
// express that at all. What it does not do is retroactively tighten a config
// that never named a face — and `rela acl audit` reports those, so an operator
// auditing for confidentiality is told which roles read every face.
//
// Returning nil rather than an enumerated set keeps the query untouched for
// every unfaced project and every un-narrowed grant: no predicate is pushed
// down, so the pre-faces fast path is byte-identical.
func roleReadFaces(role RoleDef, target string) (faces []entity.Face, all bool) {
	for _, t := range role.Read {
		if wildcardCovers(t, target) {
			return nil, true
		}
		if t == target {
			// A bare type grant addresses EVERY face — see the doc above for
			// why this differs from the write side.
			return nil, true
		}
		typ, p, isState, err := parseStateGrant(t)
		if err != nil || !isState || typ != target {
			continue
		}
		faces = append(faces, p)
	}
	return faces, false
}

// dedupeFaces removes duplicates and sorts, so a face set is stable across
// requests regardless of role iteration order — a query that reshuffles its
// arguments between identical requests defeats statement caching and makes a
// diff of two runs unreadable.
//
// Nil in, nil out: an empty set means "no face granted", which the caller
// turns into DenyAll rather than an empty predicate that would match nothing
// silently.
func dedupeFaces(in []entity.Face) []entity.Face {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[entity.Face]struct{}, len(in))
	out := make([]entity.Face, 0, len(in))
	for _, f := range in {
		if _, dup := seen[f]; dup {
			continue
		}
		seen[f] = struct{}{}
		out = append(out, f)
	}
	slices.Sort(out)
	return out
}
