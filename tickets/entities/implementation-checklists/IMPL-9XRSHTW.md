---
id: IMPL-9XRSHTW
type: implementation-checklist
title: 'Implementation: Audit tests read the database log before the writer is done'
started: "2026-12-15"
completed: "2026-12-15"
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

- Old helper, with a temporary 700 ms delay in the writer: two subtests of
`TestRecords_MutableChangeGatedThroughPolicy` fail with the error from CI.
- New helper, with the same delay: the affected tests pass 3 times in a row.
- New helper, without the delay: they pass 15 times in a row.
- With the delay and a temporary change that audits a refused change to a hidden
row, the subtest that expects no line fails, as it should.
- All of `internal/appbuild` and `internal/tenant` passes. The affected tests
also pass on the sqlite and filesystem builds.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
