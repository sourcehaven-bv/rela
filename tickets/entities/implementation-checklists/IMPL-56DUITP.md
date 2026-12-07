---
id: IMPL-56DUITP
type: implementation-checklist
title: 'Implementation: Records aggregate: totals by field'
started: "2026-12-05"
completed: "2026-12-05"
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
- [x] ~~Edge cases manually verified~~ (N/A: server-side edge cases; covered by tests)

**Verification Evidence:**
- AC 1, AC 3: `TestAggregate_ByField` (true, false and keyless points; undeclared `by` refused).
- AC 2, AC 4: the `recordstest` aggregate conformance over by = none, string, integer, boolean (with an empty string and absent values) on file, sqlite and postgres (`RELA_TEST_DATABASE_URL` on a local postgres 18): native GROUP BY equals the generic fold.
- `go test ./internal/records/... ./internal/httpapi`, golangci-lint, comment gates.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
