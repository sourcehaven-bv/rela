---
id: IMPL-B3LN0LV
type: implementation-checklist
title: 'Implementation: related() without type= on a union-target relation'
started: "2026-12-12"
completed: "2026-12-12"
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

**Verification Evidence:** On the tickets project with the built CLI
(`caused-by` reaches concept, decision, ticket and bug):
- `rela list bug --filter "related(entity, 'caused-by')"` returns 21 bugs, the same as the explicit four-way `or` of typed traversals.
- `not related(entity, 'caused-by')` returns 339; 21 + 339 = 360, the total.
- `related(entity, 'caused-by', {status='done'})` is refused with the message that suggests `type=` or the `or` form.
Tests: predicatefns (ValidateTraversals, ExpandTraversal), relresolve (gated
per-type OR, denied type, gate error, answer reuse, memstore end-to-end),
queryplan (LowerCondition `or`, negation, id; LowerScope declines; no index
derived), affordances (`visible:` load refusal names the relation and `type=`).

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
