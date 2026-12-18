package affordances

import (
	"context"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// FieldVisibleOnEveryRow reports whether the principal on ctx sees property
// on every row of entityType it can read, so a list may filter and sort on it
// without computing over a value the principal cannot see (BUG-WJSYQT).
//
// It reads the same compiled grants, role verbs and client ceiling as
// [PolicyResolver.FieldVerdicts]. That method takes the union of the roles
// that apply to a row (BUG-Y5UF3K): a role with a `visible:` block for the
// type shows what the block grants on the row, a role without one shows every
// field when it reads the row's type and face, and the client ceiling then
// removes fields. Adding a role never removes a field.
//
// A row is admitted by a role that reads its face: a global role, on every
// row or on the rows its `when:` holds for (TKT-3X3P163), or a role a
// `role_relations` entry confers. That role then also shows its fields on the
// row. So the field is visible on every row when the ceiling keeps it and,
// for every role that can admit a row and each face it can read, one of these
// shows it there: the admitting role itself, or a global role that counts on
// every row.
//
// The answer over-approximates on purpose, in the refusing direction: a grant
// with any `when:` counts as hiding, even one that does not depend on the
// row, and every role a relation can confer counts, whether or not the
// principal is linked to a row through it. Asking the
// graph which local roles the principal holds would make the refusal depend
// on rows and so turn it into an oracle. As it is, the answer depends only on
// the policy and the principal's own roles.
//
// A property the type does not declare is always visible: field verdicts deny
// only from the declared fields, so redaction never hides one. A declared
// property is refused when no [acl.Request] is bound to ctx, as FieldVerdicts
// denies every field then.
func (r *PolicyResolver) FieldVisibleOnEveryRow(ctx context.Context, entityType, property string) bool {
	return fieldOnEveryRow(ctx, r, entityType, property, false)
}

// FieldValueVisibleOnEveryRow is [PolicyResolver.FieldVisibleOnEveryRow]
// under the rules of a historical snapshot ([WithHistoricalSubject]): a
// role that a `role_relations` entry confers no longer shows a field
// itself, so on every face such a role can admit the field must be shown
// by a global role that counts on every row. The change list serves a past
// value only when it holds (TKT-60J7BMC), so a value is never shown that
// `/_history` would redact on some row of the type.
func (r *PolicyResolver) FieldValueVisibleOnEveryRow(ctx context.Context, entityType, property string) bool {
	return fieldOnEveryRow(ctx, r, entityType, property, true)
}

// fieldOnEveryRow is the shared check; historical drops the own grant of
// an admitting role the principal does not hold globally, as history
// resolves only global roles.
func fieldOnEveryRow(ctx context.Context, r *PolicyResolver, entityType, property string, historical bool) bool {
	if r.policy == nil {
		return true
	}
	def, known := r.meta.Entities[entityType]
	if !known {
		return true
	}
	if _, declared := def.Properties[property]; !declared {
		return true
	}
	globals, ceiling, req, err := globalRoleScope(ctx, r, entityType)
	if err != nil || ceiling.Hides(property) {
		return false
	}
	if !r.typesWithVisible[entityType] {
		return true
	}
	shows := func(role string) bool {
		g := r.grants.typeGrants(role, entityType)
		return g == nil || !g.declaredVisible || g.showsUnconditionally(property)
	}
	everyRow := slices.DeleteFunc(slices.Clone(globals), func(role string) bool {
		_, conditional := acl.ReadConditions(req, role, entityType)
		return conditional
	})
	showsAll := func(role string) bool { return r.grants.typeGrants(role, entityType).showsUnconditionally(property) }
	if slices.ContainsFunc(everyRow, showsAll) {
		return true
	}
	faces := declaredFaces(def.Faces)
	widest := acl.RolesOnNewRow(req, entityType)
	shownWhereRead := func(role string) bool {
		return !slices.ContainsFunc(faces, func(face entity.Face) bool {
			ownShow := shows(role) && (!historical || slices.Contains(globals, role))
			return widest.Grants(role, acl.VerbRead, face) && !ownShow &&
				!slices.ContainsFunc(everyRow, func(other string) bool {
					return shows(other) && req.RoleGrantsVerbOnFace(other, acl.VerbRead, entityType, face)
				})
		})
	}
	for _, role := range globals {
		if !shownWhereRead(role) {
			return false
		}
	}
	for _, rel := range r.policy.RoleRelations {
		if !shownWhereRead(rel.Confers) {
			return false
		}
	}
	return true
}

// declaredFaces returns the faces a type's rows can be stored at, sorted: the
// declared ones, or the zero face for a type that declares none.
func declaredFaces[V any](faces map[string]V) []entity.Face {
	if len(faces) == 0 {
		return []entity.Face{""}
	}
	out := make([]entity.Face, 0, len(faces))
	for name := range faces {
		out = append(out, entity.Face(name))
	}
	slices.Sort(out)
	return out
}

// globalRoleScope resolves the principal's global role names and its client
// field ceiling for entityType from the operation's [acl.Request], the way
// [PolicyResolver.FieldVerdicts] does. The Request also answers the role verb
// check. It fails when no Request is bound to ctx.
func globalRoleScope(
	ctx context.Context, r *PolicyResolver, entityType string,
) (roles []string, ceiling acl.FieldCeiling, req *acl.Request, err error) {
	req, err = r.requestFor(ctx)
	if err != nil {
		return nil, acl.FieldCeiling{}, nil, err
	}
	for _, a := range req.Globals().Attributions {
		roles = append(roles, a.Role)
	}
	return roles, req.FieldCeilingFor(entityType), req, nil
}

// showsUnconditionally reports whether these grants declare a `visible:`
// grant of field with no `when:`.
//
// Nil: accepted — no grants for the (role, type) show nothing.
func (g *compiledGrants) showsUnconditionally(field string) bool {
	if g == nil || !g.declaredVisible {
		return false
	}
	for _, fg := range g.visible {
		if fg.field == field && fg.program == nil {
			return true
		}
	}
	return false
}
