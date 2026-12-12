---
id: PLAN-PZ1DDNF
type: planning-checklist
title: 'Planning: Client ceiling: relation_writes axis for relation-grant edges'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: a `relation_writes:` allowlist on `client_baselines` and
`scope_grants`; load-time validation; the change to `authorizeRelationWrite`;
docs in GUIDE-acl-overview and GUIDE-acl-security. Out: a deny form, per-verb
lists, wildcards, faces; changes to `relation_grants:` itself; TKT-ZNS7V8
(affordance `relations:` grants on MCP).

**Acceptance Criteria:**
1. Baseline `create: [task]`, `relation_writes: [responsible_for]`, user holds
the relation grant's permission: creating `person --responsible_for--> task` is
allowed. Test: acl unit test on `AuthorizeWrite` with a RelationSubject.
2. Same baseline: creating a `person` entity is denied by the ceiling.
3. Same baseline: an unlisted edge from a person (`reports_to`) is denied.
4. Same baseline, user lacks the permission but holds `create: ["*"]`: the
listed edge is denied (the source-type path re-applies the ceiling).
5. A role-conferring relation in `relation_writes` fails to load; so do an
entry without a `relation_grants` entry, `*`, `type@face`, and a blank.
6. A baseline without the key behaves exactly as before.
7. A scope grant can add a relation type; a token without that scope cannot.
8. Verbs narrow through per-verb relation_grants permissions: with
`deny_permissions: [unassign-work]` the edge delete is denied while create
passes.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small change; options discussed with Jeroen in session)
- [x] ~~Searched for existing libraries~~ (N/A: internal ACL policy change)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: rela-specific ceiling model)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `verbCeiling` / `permissionCeiling` in internal/acl/ceilingcompile.go: allow
lists, scope re-open by union. The new axis is a plain list unioned the same
way.
- `relation_grants:` (RelationWriteGrant, policy.go) is the alternative satisfier
the new axis lets through the ceiling.
- `validateRelationWriteGrants` already refuses role-gated types.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `Restriction.RelationWrites []string` (`relation_writes`), trimmed in
normalizeClientAttenuation, validated in validateClientAttenuation: no blank, no
`*`, no `@`, must have a `relation_grants` entry, must not be a `role_relations`
key or the membership relation.
- `compiledCeiling.relationWrites` = baseline list plus every matched scope
grant's list; `permitsRelationWrite(t)` is true only for an active ceiling that
lists t.
- `authorizeRelationWrite`: skip `ceilingDenial(op, FromType)` only when
FromType is resolved and the ceiling lists s.Type. The relation-grant branch is
unchanged (grantsPermission still applies the permission axis, canUpdateTail
still applies the update axis through decideFromAttrs). The source-type fallback
calls decideFromAttrs, which applies ceilingDenial, so it cannot use the
opening.

Alternatives rejected (discussed with Jeroen):
- Pass the ceiling when it permits the grant's permission: widens every
existing `deny_write: ["*"]` baseline that leaves the permission axis open.
- Same, but only for an explicitly listed permission: meaning depends on
spelling, and a permission used by actions would open edges too.
- Allow create on the source type: opens entity creation and all other edges.

**Files to modify:** internal/acl/ceiling.go, ceilingcompile.go, authz_write.go,
policy.go (godoc), new tests in internal/acl; docs-project GUIDE-acl-overview,
GUIDE-acl-security; regenerated docs/.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** acl.yaml (operator config, not secret).
Validated at load; invalid entries stop the policy from loading. Runtime inputs
(relation type, source entity) arrive through the existing write path, which
resolves the source through the gated reader.

**Security-Sensitive Operations:** Threat model (agent acting under a baseline):
- Role escalation: role-conferring and membership relations are a load error
in the list; the delegate gate still runs first.
- Hidden faces: a content-scoped edge still needs update on the source face via
canUpdateTail -> decideFromAttrs, which applies the ceiling's update axis.
- Unreadable endpoints: unchanged; both ends resolve through the gated reader
(target_not_found). An empty FromType never takes the opening.
- Ceiling as a grant: impossible; the user's relation-grant permission is still
required, and the permission axis still applies.
- Silent widening on upgrade: the axis is opt-in; omitted means today's rule.
- Scope tokens: a scope can add relation types, consistent with other axes;
still bounded by the user's grants.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** AC1-4, 6, 7: table test in internal/acl driving
`AuthorizeWrite` through a bound Request with principal_type and scopes. AC5:
policy load tests. Integration: an entitymanager-level test creating the edge
through `CreateRelation` under a bound agent principal.

**Edge Cases:** Empty FromType; content-scoped edge on a face the agent cannot
update; delete and update verbs; scope grant with no baseline entry; baseline
with only `relation_writes`.

**Negative Tests:** Load errors listed in AC5; edge denied without the
permission; entity create denied; unlisted edge denied.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- A future change routes another allow source past the skipped ceiling check.
Mitigation: the skip is gated to the relation-grant branch by test AC4. Effort:
s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** GUIDE-acl-overview (relation_grants + client
attenuation), GUIDE-acl-security (client attenuation section).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-77GWYPT (significant, addressed), RR-E2G19IF
(minor, addressed), RR-1TFG05X (nit, addressed)
