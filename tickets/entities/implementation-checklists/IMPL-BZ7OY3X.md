---
id: IMPL-BZ7OY3X
type: implementation-checklist
title: 'Implementation: Task list button drops the bullet since Milkdown 7.24.0'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] ~~Edge cases from planning handled~~ (N/A: no planning checklist for a bug)
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: no new error path)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: the tests use short markdown strings)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: tested on the mounted editor, not by hand in a browser)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: covered by tests)

**Verification Evidence:**

- Before the fix, 7 tests fail with Milkdown 7.24.0, the same 7 as in CI.
- After the fix, `npm run test:run` passes (7,245 tests).
- A later run with `RELA_FULL_CORPUS=1` had one failure,
`EntityDetail.live.test.ts`, while the machine was overloaded. That test does
not use the changed code and then passed 5 times out of 5 alone.
- 17,406 entity bodies serialized with 7.23.1 and 7.24.0: 50 differ, only in
list markers. In 49 the 7.24.0 output is closer to the stored text, in 1 it is
equally close.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
