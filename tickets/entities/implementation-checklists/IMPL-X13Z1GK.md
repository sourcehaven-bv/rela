---
id: IMPL-X13Z1GK
type: implementation-checklist
title: 'Implementation: Row properties in a graph query authorization branch'
started: "2026-12-13"
completed: "2026-12-13"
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: a store query field with no user surface; TKT-3X3P163 tests it over HTTP)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: covered by the conformance suite)

**Verification Evidence:**

| Criterion | Evidence |
| --- | --- |
| 1. A branch tests its own properties | storetest graph query and matching faces cases, `RunGraphDifferential` with branch predicates |
| 2. Each face is judged on its own values | storetest matching faces case on a faced type |
| 3. A read instant reads today's row | storetest instant cases for a changed, a deleted and a reused id, on postgres and sqlite |
| 4. A malformed predicate is refused | storetest `MalformedBranchPropsAreInvalid`, every backend |

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
