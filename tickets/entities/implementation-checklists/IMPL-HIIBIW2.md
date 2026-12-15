---
id: IMPL-HIIBIW2
type: implementation-checklist
title: 'Implementation: Tenant erase tests fail when the background close is slow'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: the change is to existing tests)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: the change is to existing integration tests)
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

**Verification Evidence:** on PostgreSQL 17, with `-race`.

- Before the fix, with a temporary 3 second delay in the close, both tests fail
with the error from CI.
- After the fix, with the same delay, they pass 5 times in a row.
- After the fix, without the delay, they pass 40 times in a row.
- The whole of `internal/tenant` and `pkg/relaserver` passes.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
