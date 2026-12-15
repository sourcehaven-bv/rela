---
id: IMPL-BMRVKBM
type: implementation-checklist
title: 'Implementation: Plan changeset ops in entitymanager'
started: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units): the changeset store runs on Postgres; `TestPlan_*` run a real policy on a store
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: no caller yet; TKT-45J3MAF wires it)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: no caller yet; the tests cover them)

**Verification Evidence:**

- Plan answers like the ordinary write: `TestPlan_RefusesAsTheWriteDoes`, `TestPlan_HiddenEqualsMissing`
- Nothing is written in either write mode: `TestPlan_WritesNothing`, `TestPlanStore_RefusesWrites`
- Ops build on earlier ops: `TestPlan_BuildsOnPlannedCreate`, `TestPlan_SecondPatchBuildsOnFirst`, `TestPlan_Faces`
- Ids are reserved: `TestPlan_CreateAllocatesIDs`, `ReservedIDs` and `ReservationEnds` on both changeset stores

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
