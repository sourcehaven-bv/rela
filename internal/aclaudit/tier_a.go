package aclaudit

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
)

// tierA runs the pure-policy checks: escalation foot-guns and dead/inert
// config that need no metamodel. Order within the slice doesn't matter —
// Audit sorts the combined result.
func tierA(p *acl.Policy, perms PermissionConsumer) []Finding {
	f := make([]Finding, 0, 8)
	f = append(f, checkUngatedMembership(p)...)       // A1 / A1b
	f = append(f, checkUngatedRoleRelations(p)...)    // A2
	f = append(f, checkEveryonePrivileged(p)...)      // A3
	f = append(f, checkAssignmentsToUnknown(p)...)    // A4
	f = append(f, checkConfersUnknown(p)...)          // A5
	f = append(f, checkUngrantablePermission(p)...)   // A6
	f = append(f, checkUngrantedRelationGrants(p)...) // A6b
	f = append(f, checkDeadPermissions(p, perms)...)  // A7
	f = append(f, checkWildcardWriteSprawl(p)...)     // A9
	f = append(f, checkNameWhitespace(p)...)          // A10
	f = append(f, checkCeilings(p)...)                // A11 / A12 / A13
	f = append(f, reportConditionalGrants(p)...)      // A16
	f = append(f, checkRowGrantPropertyWritable(p)...)
	return f
}

// A16 — a role relation (or the membership relation) with a `when:`. Not a
// problem: the report lists every grant that ends on its own, with its
// condition, so a reviewer sees which access expires and when it is judged.
// The ungated case cannot reach here: the policy load refuses a `when:`
// without requires_permission.
func reportConditionalGrants(p *acl.Policy) []Finding {
	var f []Finding
	for _, rel := range slices.Sorted(maps.Keys(p.RoleRelations)) {
		def := p.RoleRelations[rel]
		if def.When == "" {
			continue
		}
		what := "confers " + def.Confers
		if rel == p.EffectiveMembershipRelation() {
			what = "is the membership relation"
		}
		f = append(f, Finding{
			Rule: "A16-conditional-grant", Severity: Info, Subject: rel,
			Detail: fmt.Sprintf("%q %s only while `%s` holds on the edge. The condition is judged "+
				"on every request at its read time (UTC); access ends at the first request after "+
				"it stops holding, and no job runs. An edge without a valid value grants nothing.",
				rel, what, def.When),
			Fix: "None needed. Writes to the edge, including its condition properties, need " +
				def.RequiresPermission + ".",
		})
	}
	return f
}

// A1 / A1b — the membership relation confers group roles via assignments but
// is not gated by requires_permission (self-promotion), or has no assignments
// to confer (inert). Covers the DEFAULT member-of too, via the same effective
// accessor the resolver uses (single source of truth).
func checkUngatedMembership(p *acl.Policy) []Finding {
	rel := p.EffectiveMembershipRelation()
	var f []Finding

	// A1b — configured a non-default membership relation but no assignments,
	// so it confers no group-level roles. (Only for non-default: the default
	// member-of with no assignments is the common "groups unused" case, not
	// worth a finding.)
	if rel != defaultMembershipRelationName() && len(p.Assignments) == 0 {
		f = append(f, Finding{
			Rule: "A1b-inert-membership", Severity: Low, Subject: rel,
			Detail: fmt.Sprintf("membership_relation %q is configured but assignments is empty, "+
				"so it confers no group-level roles", rel),
			Fix: "add an assignments mapping, or remove membership_relation if groups are unused",
		})
	}

	// A1 — the membership relation can confer a PRIVILEGED assigned role but
	// writes to it are not gated. The predicate lives on acl.Policy so this
	// finding and the boot-time startup warning can never disagree about
	// whether membership is gated (TKT-T31NKT); its privilege gate keeps A1
	// symmetric with A2 — granting yourself a read-only role is a visibility
	// choice, not an escalation path (RR-LXI3NW / RR-UR0LJU / RR-EG5D3E), so
	// a read-only group does not trip A1.
	if p.MembershipSelfPromotionOpen() {
		f = append(f, Finding{
			Rule: "A1-ungated-membership", Severity: High, Subject: rel,
			Detail: fmt.Sprintf("membership relation %q confers a privileged group role via assignments "+
				"but is not gated by requires_permission; any principal who can write a %q edge can "+
				"grant themselves that role", rel, rel),
			Fix: fmt.Sprintf("add role_relations.%s.requires_permission and grant that permission "+
				"only to admins (see docs/server-security.md)", rel),
		})
	}
	return f
}

// A2 — a role-relation confers an escalation-relevant role but is not gated
// by requires_permission: anyone who can write that edge self-grants the role.
//
// # Why this shares acl.Policy.RoleRelationEscalates with the boot refusal
//
// The predicate lives on acl.Policy and is called by BOTH this finding and
// [acl.Policy.WorldGrantRefusalReason]'s second arm, so the advisory view and
// the enforcement view cannot disagree about the condition — TKT-T31NKT's
// shared-predicate property (which A1 above already has), extended to A2 by
// Ruling 8.
//
// # The criterion is WIDER than IsPrivileged, deliberately
//
// RoleRelationEscalates uses acl's roleIsEscalationRelevant: any write verb,
// any permission, OR a read grant on a NON-DEFAULT WORLD. That last term is
// what A1's symmetry note above does not have, and it matters here:
//
//	owns:   { confers: viewer }          # ungated
//	viewer: { read: [world:published] }  # IsPrivileged: FALSE
//
// One `owns` write self-grants a published-world read. Keying on
// IsPrivileged alone would leave that silent while the server refuses to
// boot on it — an audit reporting clean on a policy that cannot start.
//
// This does NOT reintroduce the read-only false positive A1's note fights
// (RR-LXI3NW / RR-UR0LJU / RR-EG5D3E). A role holding only ordinary read
// grants is still not escalation-relevant and still produces no finding;
// only a non-default WORLD grant counts, and only because worlds are the
// thing a draft/published split exists to keep separate. Pinned by
// TestA2_ReadOnlyRoleStillSilent and
// TestRefusalIsWiderThanOrEqualToA2.
func checkUngatedRoleRelations(p *acl.Policy) []Finding {
	var f []Finding
	for _, rel := range sortedRelTypes(p) {
		if !p.RoleRelationEscalates(rel) {
			continue
		}
		def := p.RoleRelations[rel]
		f = append(f, Finding{
			Rule: "A2-ungated-role-relation", Severity: High, Subject: rel,
			Detail: fmt.Sprintf("role-relation %q confers the privileged role %q but is not gated by "+
				"requires_permission; any principal who can write a %q edge self-grants %q",
				rel, def.Confers, rel, def.Confers),
			Fix: fmt.Sprintf("add role_relations.%s.requires_permission gating the edge to a delegate role", rel),
		})
	}
	return f
}

// A3 — the built-in `everyone` role grants write/permissions: every principal
// (including anonymous) holds it. Critical. Read-only everyone is fine.
func checkEveryonePrivileged(p *acl.Policy) []Finding {
	role, ok := p.Roles[acl.EveryoneRole]
	if !ok || !isPrivileged(role) {
		return nil
	}
	return []Finding{{
		Rule: "A3-everyone-privileged", Severity: Critical, Subject: acl.EveryoneRole,
		Detail: fmt.Sprintf("role %q is held by every principal (including anonymous) and grants write "+
			"or permissions; this hands privileged capabilities to everyone", acl.EveryoneRole),
		Fix: "remove write/permission grants from the everyone role; keep only read grants there",
	}}
}

// A4 — an assignment names a role not declared in roles: silently inert.
func checkAssignmentsToUnknown(p *acl.Policy) []Finding {
	var f []Finding
	for _, key := range sortedAssignmentKeys(p) {
		role := p.Assignments[key]
		if roleDeclared(p, role) {
			continue
		}
		f = append(f, Finding{
			Rule: "A4-assignment-unknown-role", Severity: Medium, Subject: key,
			Detail: fmt.Sprintf("assignment %q -> %q names a role not declared in roles; the assignment "+
				"has no effect", key, role),
			Fix: fmt.Sprintf("declare role %q under roles, or fix the assignment", role),
		})
	}
	return f
}

// A5 — a role-relation confers a role not declared in roles: silently inert.
func checkConfersUnknown(p *acl.Policy) []Finding {
	var f []Finding
	for _, rel := range sortedRelTypes(p) {
		role := p.RoleRelations[rel].Confers
		if role == "" || roleDeclared(p, role) {
			continue
		}
		f = append(f, Finding{
			Rule: "A5-confers-unknown-role", Severity: Medium, Subject: rel,
			Detail: fmt.Sprintf("role_relations.%s confers %q which is not declared in roles; the "+
				"role-relation confers nothing", rel, role),
			Fix: fmt.Sprintf("declare role %q under roles, or fix the confers value", role),
		})
	}
	return f
}

// A6 — a requires_permission names a permission no role grants: no principal
// can write that relation. Often an intentional lockdown, so this is low and
// phrased as a question (RR-O7H3GY).
func checkUngrantablePermission(p *acl.Policy) []Finding {
	var f []Finding
	for _, rel := range sortedRelTypes(p) {
		perm := p.RoleRelations[rel].RequiresPermission
		if perm == "" || permissionGranted(p, perm) {
			continue
		}
		f = append(f, Finding{
			Rule: "A6-ungrantable-permission", Severity: Low, Subject: rel,
			Detail: fmt.Sprintf("role_relations.%s requires permission %q which no role grants, so no "+
				"principal can write a %s edge — is this an intentional lockdown?", rel, perm, rel),
			Fix: fmt.Sprintf("grant %q to a role, or remove the requires_permission gate if the "+
				"lockdown is unintended", perm),
		})
	}
	return f
}

// A6b — a relation_grants entry names a permission no role grants, so the
// grant is INERT: every relation write still falls back to the source type's
// verb grant, exactly as before the block was written.
//
// This is the operator-facing half of the relation_grants safety net. The
// block's whole purpose is to be verifiable ahead of a write, and the failure
// it must catch is config that reads as a grant and grants nothing. Medium
// rather than A6's Low, because A6's silent state is a lockdown (fails closed
// and denies) while this one is a no-op an operator may have relaxed an entity
// grant against.
func checkUngrantedRelationGrants(p *acl.Policy) []Finding {
	var f []Finding
	for _, rel := range slices.Sorted(maps.Keys(p.RelationWriteGrants)) {
		g := p.RelationWriteGrants[rel]
		for _, perm := range slices.Sorted(maps.Keys(relationGrantPermissions(g))) {
			if permissionGranted(p, perm) {
				continue
			}
			f = append(f, Finding{
				Rule: "A6b-inert-relation-grant", Severity: Medium, Subject: rel,
				Detail: fmt.Sprintf("relation_grants.%s names permission %q which no role grants, so "+
					"the grant is inert — %s writes still require the verb grant on the source "+
					"entity's type", rel, perm, rel),
				Fix: fmt.Sprintf("add %q to the permissions: of the role that should write %s edges, "+
					"or remove the entry", perm, rel),
			})
		}
	}
	return f
}

// relationGrantPermissions is the set of permission names one grant names,
// deduplicated — the shorthand names the same permission for three verbs and
// should be reported once.
func relationGrantPermissions(g acl.RelationWriteGrant) map[string]struct{} {
	out := map[string]struct{}{}
	for _, perm := range []string{g.Permission, g.Create, g.Update, g.Delete} {
		if perm != "" {
			out[perm] = struct{}{}
		}
	}
	return out
}

// A7 — a role declares a permission that no requires_permission references:
// dead config, possibly a typo of a real gate.
//
// "Referenced" is not the same as "gated by a requires_permission". rela's own
// global permissions ([acl.BuiltinPermissions]) are consumed by read paths that
// have no relation gate at all, so treating requires_permission as the only
// consumer reported live, shipped config as dead — and the remediation hint
// ("reference it in a gate, or remove it") would have revoked a working grant.
// They are seeded as used here.
//
// The same reasoning extends to permissions gating a data-entry UI surface,
// which the policy cannot see at all. Those arrive through the caller-supplied
// [PermissionConsumer] — and when none is supplied the check does not run,
// because "nobody told me what the UI references" is not evidence that nothing
// does.
func checkDeadPermissions(p *acl.Policy, perms PermissionConsumer) []Finding {
	if perms == nil {
		return nil
	}
	// Collect every permission referenced by a requires_permission gate.
	used := map[string]bool{}
	for _, def := range p.RoleRelations {
		if def.RequiresPermission != "" {
			used[def.RequiresPermission] = true
		}
	}
	// Permissions rela itself defines and consumes are live by definition.
	for _, perm := range acl.BuiltinPermissions() {
		used[perm] = true
	}
	// Permissions referenced outside acl.yaml (data-entry UI gates).
	for _, perm := range perms.UsedPermissions() {
		if perm != "" {
			used[perm] = true
		}
	}
	// relation_grants entries consume permissions too (TKT-K2VN9D). Same
	// reasoning as the gates above: counting only requires_permission would
	// report every correctly-configured relation grant as dead — a false
	// finding on exactly the config the audit exists to make trustworthy,
	// with a hint that would revoke a working grant.
	for _, g := range p.RelationWriteGrants {
		for perm := range relationGrantPermissions(g) {
			used[perm] = true
		}
	}
	var f []Finding
	for _, name := range sortedRoleNames(p) {
		rolePerms := append([]string(nil), p.Roles[name].Permissions...)
		slices.Sort(rolePerms)
		for _, perm := range rolePerms {
			// tag:<ns> guards version tags in namespace ns (TKT-VO6VG9). The
			// namespace is chosen by whoever writes the tag, so the name cannot
			// be listed in advance; rela consumes every one of them.
			if used[perm] || acl.IsTagPermission(perm) {
				continue
			}
			f = append(f, Finding{
				Rule: "A7-dead-permission", Severity: Low, Subject: name,
				Detail: fmt.Sprintf("role %q grants permission %q which nothing references — no "+
					"role_relations.requires_permission gate, no data-entry.yaml permission: key, "+
					"and it is not one of rela's built-in permissions; the permission is dead", name, perm),
				Fix: fmt.Sprintf("reference %q from a requires_permission gate or a data-entry.yaml "+
					"permission: key, or remove it (check for a typo)", perm),
			})
		}
	}
	return f
}

// A9 — a non-`everyone` role grants a WRITE wildcard ("*" on create/update/
// delete). read:["*"] is NEVER flagged — read-everything is an intentional
// visibility choice, not least-privilege sprawl (RR-UR0LJU).
func checkWildcardWriteSprawl(p *acl.Policy) []Finding {
	var f []Finding
	for _, name := range sortedRoleNames(p) {
		if name == acl.EveryoneRole {
			continue
		}
		if !hasWildcardWrite(p.Roles[name]) {
			continue
		}
		f = append(f, Finding{
			Rule: "A9-wildcard-write", Severity: Medium, Subject: name,
			Detail: fmt.Sprintf("role %q grants a write wildcard (\"*\") on create/update/delete; confirm "+
				"this role is meant to mutate every entity type", name),
			Fix: "list the specific entity types the role may write, or confirm the wildcard is intended for an admin role",
		})
	}
	return f
}

// A10 — a relation/role/type name carries leading/trailing whitespace, so it
// silently matches nothing. Checks the membership relation, role-relation
// keys, assignment values, and inherit_roles_through entries.
func checkNameWhitespace(p *acl.Policy) []Finding {
	var f []Finding
	add := func(subject, kind string) {
		f = append(f, Finding{
			Rule: "A10-name-whitespace", Severity: Low, Subject: subject,
			Detail: fmt.Sprintf("%s %q has leading/trailing whitespace and will not match what the "+
				"operator intended", kind, subject),
			Fix: "remove the surrounding whitespace",
		})
	}
	if hasLeadingTrailingSpace(p.MembershipRelation) {
		add(p.MembershipRelation, "membership_relation")
	}
	for _, rel := range sortedRelTypes(p) {
		if hasLeadingTrailingSpace(rel) {
			add(rel, "role_relations key")
		}
	}
	for _, key := range sortedAssignmentKeys(p) {
		// The key is the member/group ID that acl's Declarative.globalRoles
		// matches; a padded key silently matches no member, the same foot-gun
		// as a padded value.
		if hasLeadingTrailingSpace(key) {
			add(key, "assignment key")
		}
		if hasLeadingTrailingSpace(p.Assignments[key]) {
			add(p.Assignments[key], "assignment role")
		}
	}
	for _, rel := range p.InheritRolesThrough {
		if hasLeadingTrailingSpace(rel) {
			add(rel, "inherit_roles_through entry")
		}
	}
	return f
}

// ---- deterministic iteration helpers -----------------------------------

func sortedRelTypes(p *acl.Policy) []string {
	out := make([]string, 0, len(p.RoleRelations))
	for r := range p.RoleRelations {
		out = append(out, r)
	}
	slices.Sort(out)
	return out
}

func sortedAssignmentKeys(p *acl.Policy) []string {
	out := make([]string, 0, len(p.Assignments))
	for k := range p.Assignments {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// defaultMembershipRelationName returns the default membership relation name.
// aclaudit can't see acl's unexported const, so it derives it from a
// zero-value Policy's effective relation (the single source of truth).
func defaultMembershipRelationName() string {
	return (&acl.Policy{}).EffectiveMembershipRelation()
}
