---
id: IMPL-MZDVW0I
type: implementation-checklist
title: 'Implementation: Gate relation create and remove rules on every write path'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] Using fixture builders or factories for test data
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** Each criterion runs as a test over the real wiring,
so nothing was clicked by hand.
1. `TestRemoteMCP_RelationRules` calls the MCP server that rela-server mounts:
create and delete of a closed type are refused with one `denied-write` each, the
store is unchanged, an open type works. Both calls succeeded before the change.
2. `TestRelationGate_ScheduledLua` runs the scheduler's own Lua deps.
3. `TestRelationRules_EveryManagerWrite` covers create, delete, replace, linked
create, batch and row references.
4. `TestCalDAV_RelationRules` goes through the router.
5. `TestApplyProposal_RelationRules`.
6. `TestRelationRules_CascadeDeleteUnaffected`,
`TestRelationRules_ScopeClearUnaffected`,
`TestRelationRules_TemplateReferenceUnaffected`, `TestConvert_GatesTheCallersValues`
(with a gate that refuses every edge), `TestGated_DropsFieldGate` for triggers
and `bypass_acl`, and the default handle in 3.
7. `TestRelationRules_ManagerAgreesWithWeb` sends each case to the manager and
to the API. Promotes: `TestPromote_RelationRuleRefuses`.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
