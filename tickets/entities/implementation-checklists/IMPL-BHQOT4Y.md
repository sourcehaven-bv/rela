---
id: IMPL-BHQOT4Y
type: implementation-checklist
title: 'Implementation: Group the fields of the widest API wire types'
started: "2026-12-24"
completed: "2026-12-24"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: existing tests cover the full flow)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: internal refactor, no behaviour change)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: the test fills the types by reflection)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: golden output before and after is the verification)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**

The JSON of filled and empty values of the four types was byte-identical before
and after. `TestGroupedWireKeys` passes.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: internal refactor, no behaviour change)
- [x] No debug code left behind
