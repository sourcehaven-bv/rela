package acl

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// RowRoles answers what the roles of one request grant on the stored rows of
// one entity, conditional entries included (TKT-3X3P163). The store judges
// the conditions, on today's rows and before any change. Every write decision
// and field verdict about a row asks it; a condition is never evaluated in Go
// on a row a caller holds, which may be redacted or already changed.
//
// Read it once per decision. It is a snapshot: a write must not reuse one
// taken before it.
type RowRoles struct {
	r     *Request
	typ   string
	facts rowFacts
}

// rowFacts is what the conditions of one type say about one entity.
type rowFacts struct {
	// stored is the faces the entity has a row at.
	stored []entity.Face
	// holds maps a condition text to the faces whose row meets it.
	holds map[string][]entity.Face
	// assumed makes every condition hold on every face: there is no row yet.
	assumed bool
}

func (f rowFacts) holdsAt(when string, face entity.Face) bool {
	return f.assumed || when == "" || slices.Contains(f.holds[when], face)
}

// RolesOnRow reads the [RowRoles] of the entity id of entityType. A type no
// role grants conditionally costs no query. When the store fails, no
// condition holds. A function, because [Request] is at its plimsoll method
// line.
//
// Nil: rejected; r must be a Request from [Declarative.ForIdentity].
func RolesOnRow(ctx context.Context, r *Request, entityType, id string) RowRoles {
	rr := RowRoles{r: r, typ: entityType}
	if _, conditional := r.rowConds[entityType]; !conditional || id == "" {
		return rr
	}
	if facts, primed := primedRowFacts(ctx, r, entityType, id); primed {
		rr.facts = facts
		return rr
	}
	facts, err := loadRowFacts(ctx, r, map[string][]string{entityType: {id}})
	if err != nil {
		if !errors.Is(ctx.Err(), context.Canceled) {
			slog.ErrorContext(ctx, "acl: reading grant conditions failed; conditional grants do not count",
				"type", entityType, "id", id, "err", err)
		}
		return rr
	}
	rr.facts = facts[entityType][id]
	return rr
}

// RolesOnNewRow is the [RowRoles] of an entity that is not stored yet: every
// condition counts as met. A create has no stored row to judge, and its gate
// is the `create:` grant, which takes no condition.
func RolesOnNewRow(r *Request, entityType string) RowRoles {
	return RowRoles{r: r, typ: entityType, facts: rowFacts{assumed: true}}
}

// RolesOnUnknownRow is the [RowRoles] of a row whose conditions cannot be
// judged, such as a past version: no conditional grant counts.
func RolesOnUnknownRow(r *Request, entityType string) RowRoles {
	return RowRoles{r: r, typ: entityType}
}

// Grants reports whether role grants verb on the entity's row at face, with
// the client ceiling applied. A write verb also needs the role to read that
// row when the role reads the type conditionally.
func (rr RowRoles) Grants(role string, verb Verb, face entity.Face) bool {
	if _, conditional := rr.r.rowConds[rr.typ]; !conditional {
		return rr.r.RoleGrantsVerbOnFace(role, verb, rr.typ, face)
	}
	if !rr.r.ceilingPermitsVerb(verb, rr.typ) {
		return false
	}
	def, ok := rr.at(role, face)
	return ok && GrantsVerbOnFace(def, verb, rr.typ, face)
}

// Withholds reports whether a condition keeps role's field and relation
// blocks from counting on the row at face. For [VerbRead] that is a role
// whose `read:` condition fails there. For [VerbUpdate] and [VerbDelete] it
// is also one whose own condition for that verb fails. A role without a
// condition on the type withholds nothing.
func (rr RowRoles) Withholds(role string, verb Verb, face entity.Face) bool {
	if _, conditional := rr.r.rowConds[rr.typ]; !conditional || rr.facts.assumed {
		return false
	}
	if readsConditionally(rr.r, role, rr.typ) && !rr.Grants(role, VerbRead, face) {
		return true
	}
	return verb != VerbRead && writesConditionally(rr.r, role, verb, rr.typ) && !rr.Grants(role, verb, face)
}

// ReadableRows names the rows of a type on which a conditional `read:` entry
// holds: every Props predicate matches, on one of Faces. Empty Props match
// every row, and nil Faces every face.
type ReadableRows struct {
	Props []store.PropPredicate
	Faces []entity.Face
}

// ReadConditions returns the rows of entityType that the named role reads,
// as a union, when the role reads the type under a condition. conditional is
// false for any other role. The client ceiling applies, and a condition that
// cannot hold at the request's read time gives no entry.
func ReadConditions(r *Request, roleName, entityType string) (rows []ReadableRows, conditional bool) {
	if !readsConditionally(r, roleName, entityType) {
		return nil, false
	}
	role, _ := r.roleFor(roleName)
	if faces, _ := roleReadFaces(role, entityType); len(faces) > 0 {
		rows = append(rows, ReadableRows{Faces: dedupeFaces(faces)})
	}
	for _, g := range role.rowsFor(VerbRead, entityType) {
		cond := r.rowConds[entityType][g.When]
		if !cond.ok || len(cond.preds) == 0 {
			continue
		}
		rc := ReadableRows{Props: cond.preds}
		if _, face, named, _ := parseStateGrant(g.Entry); named {
			rc.Faces = []entity.Face{face}
		}
		rows = append(rows, rc)
	}
	return rows, true
}

// at returns role as it applies to the row at face: the entries whose
// condition holds there are back in the verb lists, and the client ceiling
// has narrowed the result.
func (rr RowRoles) at(name string, face entity.Face) (RoleDef, bool) {
	return roleWith(rr.r, name, func(role RoleDef) RoleDef {
		if !rr.readsAt(role, face) {
			return role
		}
		for _, g := range role.Rows {
			if g.Type() != rr.typ || !g.coversFace(face) || !rr.facts.holdsAt(g.When, face) {
				continue
			}
			switch g.Verb {
			case VerbRead:
				role.Read = withEntry(role.Read, rr.typ, face)
			case VerbUpdate:
				role.Update = withEntry(role.Update, rr.typ, face)
			case VerbDelete:
				role.Delete = withEntry(role.Delete, rr.typ, face)
			case VerbRename:
				role.Rename = withEntry(role.Rename, rr.typ, "")
			case VerbConvert:
				role.Convert = withEntry(role.Convert, rr.typ, "")
			default:
			}
		}
		return role
	})
}

// onFamily returns role as it applies to the whole entity: its moved
// `rename:` and `convert:` entries count when the role reads every stored
// face.
func (rr RowRoles) onFamily(name string) (RoleDef, bool) {
	return roleWith(rr.r, name, func(role RoleDef) RoleDef {
		if !rr.readsFamily(role) {
			return role
		}
		for _, g := range role.Rows {
			switch {
			case g.Type() != rr.typ:
			case g.Verb == VerbRename:
				role.Rename = withEntry(role.Rename, rr.typ, "")
			case g.Verb == VerbConvert:
				role.Convert = withEntry(role.Convert, rr.typ, "")
			}
		}
		return role
	})
}

func (rr RowRoles) readsFamily(role RoleDef) bool {
	if rr.facts.assumed {
		return true
	}
	return len(rr.facts.stored) > 0 && !slices.ContainsFunc(rr.facts.stored, func(f entity.Face) bool {
		return !rr.readsAt(role, f)
	})
}

// absent reports that the entity has no row at face while its conditions
// were read: there is nothing at that face to judge.
func (f rowFacts) absent(face entity.Face) bool {
	return !f.failed() && !f.assumed && !slices.Contains(f.stored, face)
}

// allowsEdge reports whether the global role name grants op on an edge whose
// source is the entity's row at face. attrs are all roles the principal
// holds on the entity, local ones included.
//
// The role itself must grant op on the type. On a row its own conditions do
// not cover, it counts only where another role of the principal, such as the
// one an owner edge confers, allows the change of that row. So a local role
// never authorizes an edge by itself, and the owner of a private row can
// still link it.
func (rr RowRoles) allowsEdge(name string, attrs []RoleAttribution, op Op, face entity.Face) bool {
	declared, ok := RolesOnNewRow(rr.r, rr.typ).at(name, face)
	if !ok || !GrantsVerbOnState(declared, op, rr.typ, face) {
		return false
	}
	if len(declaredRows(rr.r, name, rr.typ)) == 0 {
		return true
	}
	if rr.facts.absent(face) && (op == OpCreate || len(rr.facts.stored) > 0) {
		return true
	}
	need := Verb(op)
	if op == OpCreate {
		need = VerbRead
		if writesConditionally(rr.r, name, VerbUpdate, rr.typ) {
			need = VerbUpdate
		}
	}
	return slices.ContainsFunc(attrs, func(a RoleAttribution) bool { return rr.Grants(a.Role, need, face) })
}

// edgePermissionHolders keeps the roles in global whose permissions may
// satisfy `relation_grants:` on an edge from the entity: a role that reads
// the type conditionally counts only when some role in onRow reads a stored
// face of it.
func (rr RowRoles) edgePermissionHolders(global, onRow []RoleAttribution) []RoleAttribution {
	if _, conditional := rr.r.rowConds[rr.typ]; !conditional {
		return global
	}
	if !rr.facts.failed() && len(rr.facts.stored) == 0 {
		return global
	}
	readable := slices.ContainsFunc(onRow, func(a RoleAttribution) bool {
		role, ok := rr.r.roleFor(a.Role)
		return ok && rr.readsSomeFace(role)
	})
	return slices.DeleteFunc(slices.Clone(global), func(a RoleAttribution) bool {
		return readsConditionally(rr.r, a.Role, rr.typ) && !readable
	})
}

// readsSomeFace reports whether role reads a stored face of the entity.
func (rr RowRoles) readsSomeFace(role RoleDef) bool {
	return slices.ContainsFunc(rr.facts.stored, func(f entity.Face) bool { return rr.readsAt(role, f) })
}

// readsAt reports whether role reads the row at face, by a plain entry or by
// one whose condition holds.
func (rr RowRoles) readsAt(role RoleDef, face entity.Face) bool {
	if faces, all := roleReadFaces(role, rr.typ); all || slices.Contains(faces, face) {
		return true
	}
	return slices.ContainsFunc(role.rowsFor(VerbRead, rr.typ), func(g RowGrant) bool {
		return g.coversFace(face) && rr.facts.holdsAt(g.When, face)
	})
}

// withEntry returns list with the entry for typ at face added. It never
// writes into list, which belongs to the policy.
func withEntry(list []string, typ string, face entity.Face) []string {
	entry := typ
	if !face.IsImplicit() {
		entry = typ + entity.StateRefSeparator + face.String()
	}
	return append(slices.Clip(list), entry)
}

// RolesForSubject returns the roles r's principal holds on the entity id, as
// [Request.ForEntity] does, without the roles whose conditional `read:` fails
// on it. Use it for a question that names a role, such as who may complete a
// flow step; [Request.HoldsPermissionForEntity] applies the same rule.
func RolesForSubject(ctx context.Context, r *Request, id string) []RoleAttribution {
	return rolesApplyingTo(ctx, r, id, r.computeForEntity(ctx, id))
}

// RowsWithGlobalPermission reports which of ids carry perm through a global
// role, leaving out the rows where that role's conditional `read:` fails. It
// costs at most one batched store read, so a list page can ask it.
func RowsWithGlobalPermission(ctx context.Context, r *Request, perm string, ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	attrs := r.Globals().Attributions
	if !r.grantsPermission(attrs, perm) {
		return out
	}
	holders := slices.DeleteFunc(slices.Clone(attrs), func(a RoleAttribution) bool {
		return !r.grantsPermission([]RoleAttribution{a}, perm)
	})
	ctx = primeRowFacts(ctx, r, ids)
	for _, id := range ids {
		out[id] = len(rolesApplyingTo(ctx, r, id, holders)) > 0
	}
	return out
}

// rolesApplyingTo keeps the attributions whose role counts on the entity id
// when its type is not known to the caller. A role that reads the entity's
// type conditionally counts only when it reads one of its stored faces. An
// id that is not stored keeps every role.
func rolesApplyingTo(ctx context.Context, r *Request, id string, attrs []RoleAttribution) []RoleAttribution {
	onType := map[string]RowRoles{}
	var types []string
	for _, a := range attrs {
		for typ := range r.rowConds {
			if readsConditionally(r, a.Role, typ) && !slices.Contains(types, typ) {
				types = append(types, typ)
			}
		}
	}
	if len(types) == 0 {
		return attrs
	}
	for _, typ := range types {
		onType[typ] = RolesOnRow(ctx, r, typ, id)
	}
	return slices.DeleteFunc(slices.Clone(attrs), func(a RoleAttribution) bool {
		role, ok := r.roleFor(a.Role)
		return ok && slices.ContainsFunc(types, func(typ string) bool {
			rr := onType[typ]
			return readsConditionally(r, a.Role, typ) &&
				(rr.facts.failed() || len(rr.facts.stored) > 0 && !rr.readsSomeFace(role))
		})
	})
}

// matcherFor returns the store view of the transaction ctx carries, or the
// store the policy was wired with. A write asks its conditions again inside
// its transaction, and must then see the rows that transaction sees.
func matcherFor(ctx context.Context, r *Request) FaceMatcher {
	if view := store.TxView(ctx); view != nil {
		if m, ok := view.(FaceMatcher); ok {
			return m
		}
	}
	return r.d.faceMatcher
}

// WriteDependsOnRow reports whether a's verdict on writing a stored row of
// entityType can depend on the row's property values, because a role names
// the type in a conditional `read:`, `update:` or `delete:` entry. Such a
// write is authorized again inside its transaction, since another writer can
// change the row after the first check.
func WriteDependsOnRow(a ACL, entityType string) bool {
	d, ok := a.(*Declarative)
	if !ok {
		return false
	}
	for _, role := range d.policy.Roles {
		if slices.ContainsFunc(role.Rows, func(g RowGrant) bool { return g.Type() == entityType }) {
			return true
		}
	}
	return false
}

// failed reports that the facts could not be read. A read that succeeded has
// a non-nil holds map.
func (f rowFacts) failed() bool { return !f.assumed && f.holds == nil }

// loadRowFacts reads, in one store call, which faces each id has and which of
// them meet each condition of its type. Types without conditions are skipped.
// The conditions read today's rows even under a read instant, as the read
// gate does (DEC-TDEF3GD).
func loadRowFacts(
	ctx context.Context, r *Request, idsByType map[string][]string,
) (map[string]map[string]rowFacts, error) {
	type question struct{ typ, when string }
	var probes []store.FaceProbe
	var asked []question
	out := map[string]map[string]rowFacts{}
	for _, typ := range slices.Sorted(maps.Keys(idsByType)) {
		conds, conditional := r.rowConds[typ]
		ids := idsByType[typ]
		if !conditional || len(ids) == 0 {
			continue
		}
		out[typ] = make(map[string]rowFacts, len(ids))
		for _, id := range ids {
			out[typ][id] = rowFacts{holds: map[string][]entity.Face{}}
		}
		probes = append(probes, store.FaceProbe{
			Query: store.GraphQuery{EntityType: typ, Faces: store.AllFaces()}, IDs: ids,
		})
		asked = append(asked, question{typ: typ})
		for _, when := range slices.Sorted(maps.Keys(conds)) {
			if !conds[when].ok {
				continue
			}
			probes = append(probes, store.FaceProbe{IDs: ids, Query: store.GraphQuery{
				EntityType: typ, Faces: store.AllFaces(), Any: []store.GraphBranch{{Props: conds[when].preds}},
			}})
			asked = append(asked, question{typ: typ, when: when})
		}
	}
	if len(probes) == 0 {
		return out, nil
	}
	answers, err := matcherFor(ctx, r).MatchingFacesBatch(store.ReadToday(ctx), probes)
	if err != nil {
		return nil, fmt.Errorf("acl: grant conditions: %w", err)
	}
	if len(answers) != len(probes) {
		return nil, fmt.Errorf("acl: grant conditions: %d answers for %d questions", len(answers), len(probes))
	}
	for i, q := range asked {
		for id, faces := range answers[i] {
			facts, known := out[q.typ][id]
			if !known {
				continue
			}
			if q.when == "" {
				facts.stored = faces
			} else {
				facts.holds[q.when] = faces
			}
			out[q.typ][id] = facts
		}
	}
	return out, nil
}

// rowFactsPrimeKey carries a [rowFactsPrime] on ctx.
type rowFactsPrimeKey struct{}

// rowFactsPrime holds the facts of a page of entities for one [Request].
type rowFactsPrime struct {
	req    *Request
	byType map[string]map[string]rowFacts
	parent *rowFactsPrime
}

// primeRowFacts is the conditional half of [PrimeLocalRoles]: it reads the
// conditions of every id in one store call. The types of the ids are not
// known, so it asks for each type that has conditions; an id of another type
// matches nothing there. A failure returns ctx unchanged, and the per-entity
// reads then answer as before.
func primeRowFacts(ctx context.Context, r *Request, ids []string) context.Context {
	if len(r.rowConds) == 0 || len(ids) == 0 {
		return ctx
	}
	parent, _ := ctx.Value(rowFactsPrimeKey{}).(*rowFactsPrime)
	todo := map[string][]string{}
	unique := slices.Compact(slices.Sorted(slices.Values(ids)))
	for typ := range r.rowConds {
		for _, id := range unique {
			if _, done := parent.lookup(r, typ, id); !done && id != "" {
				todo[typ] = append(todo[typ], id)
			}
		}
	}
	if len(todo) == 0 {
		return ctx
	}
	facts, err := loadRowFacts(ctx, r, todo)
	if err != nil {
		if !errors.Is(ctx.Err(), context.Canceled) {
			slog.WarnContext(ctx, "acl: batching grant conditions failed; checking per entity",
				"entities", len(unique), "err", err)
		}
		return ctx
	}
	return context.WithValue(ctx, rowFactsPrimeKey{}, &rowFactsPrime{req: r, byType: facts, parent: parent})
}

// primedRowFacts returns the primed facts of one entity, if ctx holds them.
func primedRowFacts(ctx context.Context, r *Request, typ, id string) (rowFacts, bool) {
	p, _ := ctx.Value(rowFactsPrimeKey{}).(*rowFactsPrime)
	return p.lookup(r, typ, id)
}

func (p *rowFactsPrime) lookup(r *Request, typ, id string) (rowFacts, bool) {
	for ; p != nil; p = p.parent {
		if facts, ok := p.byType[typ][id]; ok && p.req == r {
			return facts, true
		}
	}
	return rowFacts{}, false
}
