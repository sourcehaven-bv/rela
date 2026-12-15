---
id: IMPL-8BLNS6V
type: implementation-checklist
title: 'Implementation: Correct the viewConditions field godoc on a nil compiler'
started: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: comment only)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: comment only)
- [x] Happy path implemented
- [x] ~~Edge cases from planning handled~~ (N/A: comment only)
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: comment only)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: no tests)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: no tests)
- [x] ~~Only specifying values that matter for the test~~ (N/A: no tests)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no tests)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no tests)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: comment only)

**Verification Evidence:** a throwaway HTTP test (not committed) with no compiler wired: `GET /api/v1/tickets?list_id=...` and `?kanban_id=...` on a view with a condition answer 500 `view_condition_not_compiled` with no rows. `TestViewCondition_BrokenConditionFailsOnlyItsOwnView` pins the 500 for a condition that does not compile, and `TestExecuteViewWithCondition_NoCompilerFails` and `_UncompiledFails` pin the traverse step error, which `writeViewError` answers with 422. `just comment-lint` and golangci-lint on `internal/httpapi` are clean.
<!-- Document what you tested and the results -->

## Quality

- [x] Code follows project patterns (check similar code)
- [x] ~~Checked for DRY opportunities — repeated literals, expressions, or~~ (N/A: comment only)
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
