---
id: IMPL-BUO0SK7
type: implementation-checklist
title: 'Implementation: related() and flow runs over a conditionally read type'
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: automated tests cover the list
endpoint and every backend)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: automated tests cover the list
endpoint and every backend)

**Verification Evidence:**

- AC1, AC2: `TestGateTraversal_ReachesWhatAListShows` compares traversal and
list for ten users, three worlds and a restricted client.
- AC3: `TestFlowRunReadQuery_ConditionalSubject`, who-can included.
- AC4: `TestFoldHop_RefusesWhatItCannotCarry` and the two HTTP 422 tests.
- AC5: `RunEndpointGateTests` passes on memory, fs, sqlite and postgres. The
randomized comparison and the read instant cases pass on sqlite and postgres.
- HTTP: `TestQueryScopeTraversal_ConditionalRead` runs the list endpoint with
`related(...)` and `not related(...)`.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
