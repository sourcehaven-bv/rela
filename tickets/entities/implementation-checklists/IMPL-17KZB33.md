---
id: IMPL-17KZB33
type: implementation-checklist
title: 'Implementation: Split updates and deletes into prepare, write and follow-up'
started: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests: the existing tests cover the moved code; the read gate guard has a new planted case
- [x] ~~Integration tests written~~ (N/A: no new behaviour)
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: no behaviour change)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: no behaviour change; a review compared every path)

**Verification Evidence:**

- The tests of `internal/entitymanager` pass without a change, apart from the read gate guard, in the default and sqlite builds, and the concurrency tests on postgres with `-race`.
- A reviewer compared the old and new code path by path and found them equal.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
