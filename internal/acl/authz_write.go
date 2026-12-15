package acl

import (
	"context"
	"fmt"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// authorizeWrite implements per-Request write authz. v1 only:
//   - subject-aware dispatch (EntitySubject vs RelationSubject)
//   - entity-id-aware local-role evaluation for EntitySubject
//   - primary-source attribution surfaced in the Decision
//
// A nil Subject is a programmer error: every production caller in
// entitymanager / httpapi populates Subject, and tests use
// EntitySubject{} / RelationSubject{} explicitly. The legacy
// "fall through to global-roles-only" path that briefly existed
// during the v0→v1 migration was removed (RR-X1TE) because it could
// silently downgrade an unstamped principal to v0 semantics without
// the isUnstamped check.
func (r *Request) authorizeWrite(ctx context.Context, req WriteRequest) Decision {
	switch s := req.Subject.(type) {
	case EntitySubject:
		return r.authorizeEntityWrite(ctx, req.Op, s)
	case RelationSubject:
		return r.authorizeRelationWrite(ctx, req.Op, s)
	default:
		// Sealed sum (incl. nil Subject): unreachable from any well-formed
		// caller. Panic so a missing case or a forgotten Subject surfaces
		// in CI rather than as silent-deny in production.
		panic(fmt.Sprintf("acl: unhandled Subject variant %T", s))
	}
}

func (r *Request) authorizeEntityWrite(ctx context.Context, op Op, s EntitySubject) Decision {
	// With an ID, fold in local-role probes; without, globals-only
	// (Op=Create has no ID yet at authz time).
	var attrs []RoleAttribution
	if s.id != "" {
		attrs = r.computeForEntity(ctx, s.id)
	} else {
		attrs = r.Globals().Attributions
	}
	// The ceiling runs before any grant; see ceilingDenial. It is shared with
	// AuthorizePreRoleWrite, so an elevated write meets the same limit.
	if deny := entityPreRoleDenial(r, attrs, op, s); deny != nil {
		return *deny
	}
	rows := RolesOnRow(ctx, r, s.typ, s.id)
	if s.family {
		return r.decideFamily(attrs, rows, op, s.typ)
	}
	return r.decideFromAttrs(attrs, rows, op, s.typ, s.face, "no role grants %s on type %q")
}

// decideFamily decides op on every face of an entity of type target from
// the roles in attrs. Rename and conversion have dedicated family grants.
//
// The local roles in attrs are conferred through identity-scoped relations
// only (Policy.validateIdentityStructure refuses a content-scoped conferring
// relation at load), so a role acquired here applies to the entity as a
// whole and may authorize a family operation. A role that reads the type
// under a condition grants one only when it reads every stored face.
//
// The reason names the type and never a face: the decision does not depend
// on which faces exist, and a denial must not suggest that it did.
//
// The caller has already applied the ceiling, including a conversion's
// destination check (entityPreRoleDenial).
func (r *Request) decideFamily(attrs []RoleAttribution, rows RowRoles, op Op, target string) Decision {
	if op == OpRename || op == OpConvert {
		for _, a := range attrs {
			role, ok := rows.onFamily(a.Role)
			if !ok {
				continue
			}
			switch op {
			case OpRename:
				if grantsFamilyRename(role, target) {
					return Decision{Allow: true, RuleKind: "role-grant", RuleID: a.Role, Attributions: attrs}
				}
			case OpConvert:
				if grantsFamilyConvert(role, target) {
					return Decision{Allow: true, RuleKind: "role-grant", RuleID: a.Role, Attributions: attrs}
				}
			case OpCreate, OpUpdate, OpDelete:
				continue
			}
		}
	}
	return Decision{
		Allow:        false,
		RuleKind:     "role-grant",
		RuleID:       "-",
		Reason:       fmt.Sprintf("no role grants %s on every face of type %q", op, target),
		Attributions: attrs,
	}
}

func grantsFamilyConvert(role RoleDef, target string) bool {
	for _, entry := range role.Convert {
		if coversType(entry, target) {
			return true
		}
	}
	return false
}

// grantsFamilyRename reports whether role's `rename:` list covers target.
// "*" ranges over types, and a family has no face to leave out, so it covers
// every type. A face-named entry is refused at load and never matches here.
func grantsFamilyRename(role RoleDef, target string) bool {
	for _, entry := range role.Rename {
		if coversType(entry, target) {
			return true
		}
	}
	return false
}

func (r *Request) authorizeRelationWrite(ctx context.Context, op Op, s RelationSubject) Decision {
	rows, onRow := edgeSource(ctx, r, op, s)
	return decideRelationWrite(r, op, s, rows, onRow)
}

// decideRelationWrite is Request.authorizeRelationWrite once the source row
// has been read: rows is what it says about conditional grants, and onRow is
// every role the principal holds on it.
func decideRelationWrite(r *Request, op Op, s RelationSubject, rows RowRoles, onRow []RoleAttribution) Decision {
	// Delegate-X gate for role-relation writes.
	if rr, ok := r.d.policy.RoleRelations[s.Type]; ok && rr.RequiresPermission != "" {
		if !r.holdsPermission(rr.RequiresPermission) {
			return Decision{
				Allow:    false,
				RuleKind: "delegate-permission",
				RuleID:   rr.RequiresPermission,
				Reason: fmt.Sprintf("writing %q relations requires permission %q",
					s.Type, rr.RequiresPermission),
			}
		}
	}
	// Type-level gate: principal needs the matching verb grant on the source
	// entity's type. A relation create checks the source type's `create` grant
	// (consistent with entity create); the To side is not part of
	// RelationSubject — see that type's godoc for the rationale (RR-F9M9).
	//
	// Globals only, never computeForEntity: sourcing this from locally-conferred
	// roles would let a role conferred ON an entity authorize edges FROM it,
	// which is the delegate-X inversion in a different dress. onRow holds the
	// local roles too, but only to judge the source row (RowRoles.allowsEdge).
	attrs := r.Globals().Attributions

	// The ceiling is checked before any grant, exactly as on the entity path —
	// see ceilingDenial for why roleFor alone is not enough. Note it keys on
	// FromType while the relation grant below keys on s.Type: entity types are
	// the ceiling's vocabulary, so `deny_write: ["*"]` denies every relation
	// write, while `deny_write: [person]` does not deny an edge from a
	// non-person. That asymmetry is deliberate.
	if !r.ceiling.opensRelation(s) {
		if deny := r.ceilingDenial(attrs, op, s.FromType); deny != nil {
			return *deny
		}
	}

	// `relation_grants:` — an ALTERNATIVE SATISFIER of the source-type verb
	// grant below, never a short-circuit: the delegate-X gate above has had its
	// say. The ceiling just above has too, unless the type is listed under
	// `relation_writes:`; then decideFromAttrs applies it to the source type.
	//
	// Gated on a resolved FromType. Four of the five RelationSubject call sites
	// leave it empty when the source entity is missing or unreadable, and today
	// that fails closed because no role lists "". Honoring a relation grant on
	// an empty FromType would silently turn "source unresolvable ⇒ deny" into
	// "⇒ allow" — the grant keys on the caller-supplied relation type, which is
	// always populated, so nothing else would be checked.
	//
	// A relation grant does not reach into a face the principal cannot update
	// (D4, TKT-KQXVF7). A named tail means a `scope: content` edge, which is
	// part of that face's content, so the grant must not stand in for write
	// access to `policy@published` when the principal has none.
	tailBlocked := false
	if s.FromType != "" {
		perm, ok := r.d.policy.relationPermissionFor(s.Type, op)
		if ok && r.grantsPermission(rows.edgePermissionHolders(attrs, onRow), perm) {
			if r.canUpdateTail(attrs, rows, s) {
				return Decision{
					Allow:        true,
					RuleKind:     "relation-grant",
					RuleID:       perm,
					Attributions: attrs,
				}
			}
			tailBlocked = true
		}
	}

	// The SOURCE's face, so a `scope: content` edge is authorized against the
	// state it actually belongs to (BUG-64MU2Q): a principal granted
	// `policy@draft` must not write the published face's edges. The zero face
	// is the default state, which every faceless type addresses, so existing
	// grants keep their meaning.
	//
	// An identity-scoped edge from a faced source lists the type's declared
	// faces in FamilyFaces, and every one must allow the verb: the edge
	// belongs to the entity as a whole (D4). Such a denial names no face:
	// the decision covers the type's faces, not this entity's.
	//
	// Only the source has a face; entity.Relation has no ToFace, so there is
	// no target-side state to authorize.
	faces := s.FamilyFaces
	family := len(faces) > 0
	if !family {
		faces = []entity.Face{s.FromFace}
	}
	var d Decision
	for _, face := range faces {
		d = r.decideEdge(attrs, onRow, rows, op, s.FromType, face)
		if !d.Allow {
			switch {
			case family:
				d.Reason += " on every face it declares (an identity-scoped relation belongs to the whole entity)"
			case !face.IsImplicit():
				d.Reason = fmt.Sprintf("%s at face %q", d.Reason, face)
			}
			d.Reason = r.explainRelationDenial(d.Reason, s, op, tailBlocked)
			return d
		}
	}
	return d
}

// canUpdateTail reports whether the principal may update the face a
// content-scoped edge belongs to. The zero tail is an identity edge or a
// faceless source, which a relation grant covers without a face check.
func (r *Request) canUpdateTail(attrs []RoleAttribution, rows RowRoles, s RelationSubject) bool {
	if s.FromFace.IsImplicit() {
		return true
	}
	return r.decideFromAttrs(attrs, rows, OpUpdate, s.FromType, s.FromFace, "%s %s").Allow
}

// explainRelationDenial appends the relation_grants path to a denial reason
// when the policy declares one for this relation type. Without it an operator
// who configured `relation_grants:` and then got denied reads a message about
// the SOURCE TYPE and has no hint that a second, closer rule was consulted.
//
// That is the incident's second root cause in miniature: the gate knew exactly
// why it said no, and said something else.
func (r *Request) explainRelationDenial(reason string, s RelationSubject, op Op, tailBlocked bool) string {
	perm, ok := r.d.policy.relationPermissionFor(s.Type, op)
	if !ok {
		return reason
	}
	if tailBlocked {
		return fmt.Sprintf("%s; relation_grants.%s grants permission %q, but the edge belongs to "+
			"face %q, which no role lets you update", reason, s.Type, perm, s.FromFace)
	}
	if s.FromType == "" {
		return fmt.Sprintf("%s; relation_grants.%s would accept permission %q, but the "+
			"source entity's type could not be resolved", reason, s.Type, perm)
	}
	if r.ceiling.opensRelation(s) {
		return r.ceiling.explainOpenedRelationDenial(reason, s, perm)
	}
	return fmt.Sprintf("%s; nor does any role grant permission %q "+
		"(relation_grants.%s)", reason, perm, s.Type)
}

// edgeSource returns what s's stored source row says about conditional
// grants, and the roles the principal holds on it. The local roles are read
// only for a type with conditional grants, and only to judge that row; see
// RowRoles.allowsEdge. A create without a source id is an edge from an entity
// that has no id yet, so there is no row to judge.
func edgeSource(ctx context.Context, r *Request, op Op, s RelationSubject) (rows RowRoles, onRow []RoleAttribution) {
	globals := r.Globals().Attributions
	if op == OpCreate && s.FromID == "" {
		return RolesOnNewRow(r, s.FromType), globals
	}
	rows = RolesOnRow(ctx, r, s.FromType, s.FromID)
	if _, conditional := r.rowConds[s.FromType]; !conditional {
		return rows, globals
	}
	return rows, r.computeForEntity(ctx, s.FromID)
}

// RelationWriteReach reports whether r may write an edge of s's shape from
// every stored row of s.FromType, and whether from some of them at least. The
// two differ only for a type with conditional grants. It is for a report: a
// write asks [Request.AuthorizeWrite] about its own source. Like
// [AuthorizeProposal] it does not look at the write mode.
func RelationWriteReach(r *Request, op Op, s RelationSubject) (every, some bool) {
	if unmatchedDenial(r) != nil {
		return false, false
	}
	globals := r.Globals().Attributions
	every = decideRelationWrite(r, op, s, RolesOnUnknownRow(r, s.FromType), globals).Allow
	some = every || decideRelationWrite(r, op, s, RolesOnNewRow(r, s.FromType), globals).Allow
	return every, some
}

// decideEdge is Request.decideFromAttrs for an edge from the source row at
// face: attrs are the global roles, onRow all roles on the source entity.
func (r *Request) decideEdge(
	attrs, onRow []RoleAttribution, rows RowRoles, op Op, fromType string, face entity.Face,
) Decision {
	granting := attrs
	if _, conditional := r.rowConds[fromType]; conditional {
		granting = slices.DeleteFunc(slices.Clone(attrs), func(a RoleAttribution) bool {
			return !rows.allowsEdge(a.Role, onRow, op, face)
		})
		rows = RolesOnNewRow(r, fromType)
	}
	d := r.decideFromAttrs(granting, rows, op, fromType, face, "no role grants %s on relations from type %q")
	d.Attributions = attrs
	return d
}

// decideFromAttrs returns an allow Decision when any role in `attrs`
// grants the verb `op` on `target`; otherwise a structured deny with the
// reason templated against the verb and target.
//
// The full attribution set propagates into the returned Decision on
// both branches so audit consumers can record every (role, source)
// the resolver considered (AC7). The wire 403 path
// ([ForbiddenError.Error]) ignores Attributions — only audit reads it.
func (r *Request) decideFromAttrs(
	attrs []RoleAttribution, rows RowRoles, op Op, target string, ptr entity.Face, denyFmt string,
) Decision {
	// The client ceiling is checked before any role, because it can only
	// remove: if it denies this verb on this type, no role can grant it. The
	// deny names the ceiling rather than a role, so an operator reading the
	// audit log can tell "your policy grants nothing" apart from "your policy
	// grants it, but this client is attenuated" — two very different fixes.
	//
	// It also closes the wildcard gap: a role holding `update: ["*"]` under a
	// `deny_update: [person]` ceiling keeps its wildcard through roleFor (a
	// plain list cannot spell "all except person"), so the denial must be
	// applied here.
	if deny := r.ceilingDenial(attrs, op, target); deny != nil {
		return *deny
	}
	for _, a := range attrs {
		role, ok := rows.at(a.Role, ptr)
		// coverage-ignore: defensive: attrs come from Declarative.globalRoles/computeForEntity, which already skip
		// roles not defined in policy.Roles, so ok is always true here
		if !ok {
			continue
		}
		if GrantsVerbOnState(role, op, target, ptr) {
			return Decision{
				Allow:        true,
				RuleKind:     "role-grant",
				RuleID:       a.Role,
				Attributions: attrs,
			}
		}
	}
	return Decision{
		Allow:        false,
		RuleKind:     "role-grant",
		RuleID:       "-",
		Reason:       fmt.Sprintf(denyFmt, op, target),
		Attributions: attrs,
	}
}

// ceilingDenial returns the structured client-ceiling denial when the ceiling
// withholds op on target, or nil when it permits. Extracted so both write paths
// apply the clamp in the same position without decideFromAttrs having to know
// which grant sources each path can satisfy.
//
// It must run before any grant is consulted, and its result must be able to
// deny even when some other source would allow: filterTypes deliberately
// PRESERVES a role's "*" under a pure denial (a plain allowlist cannot spell
// "all except X"), so the RoleDef returned by roleFor still looks permissive
// under the common `deny_write: ["*"]` shape. permitsVerb is what actually
// gates. Any new allow source that skips this call escapes the ceiling
// entirely, which would make a ceiling GRANT — see ceiling.go.
func (r *Request) ceilingDenial(attrs []RoleAttribution, op Op, target string) *Decision {
	if r.ceiling.permitsVerb(op, target) {
		return nil
	}
	return &Decision{
		Allow:    false,
		RuleKind: "client-ceiling",
		RuleID:   r.ceiling.name,
		Reason: fmt.Sprintf(
			"client baseline %q does not permit %s on %q for principal type %q",
			r.ceiling.name, op, target, r.principal.PrincipalType()),
		Attributions: attrs,
	}
}

// conversionCeilingDenial applies the client ceiling to the destination of a
// conversion. A conversion creates an entity of type convertTo, so a ceiling
// that withholds create on that type must also withhold the conversion;
// otherwise `convert:` would be a way around it. The check uses the ceiling's
// create axis through [compiledCeiling.permitsVerb], so it adds no new deny
// primitive. Without an active ceiling it never denies. Under one, a request
// that does not name its destination is refused, because the ceiling cannot
// be checked.
func (r *Request) conversionCeilingDenial(attrs []RoleAttribution, source, convertTo string) *Decision {
	if !r.ceiling.active {
		return nil
	}
	if convertTo != "" && r.ceiling.permitsVerb(OpCreate, convertTo) {
		return nil
	}
	reason := fmt.Sprintf("client baseline %q does not permit create on %q, the destination of a conversion "+
		"from %q, for principal type %q", r.ceiling.name, convertTo, source, r.principal.PrincipalType())
	if convertTo == "" {
		reason = fmt.Sprintf("client baseline %q applies, and a conversion from %q must name its destination type",
			r.ceiling.name, source)
	}
	return &Decision{
		Allow:        false,
		RuleKind:     "client-ceiling",
		RuleID:       r.ceiling.name,
		Reason:       reason,
		Attributions: attrs,
	}
}
