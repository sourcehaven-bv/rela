---
id: IMPL-XK3N63J
type: implementation-checklist
title: 'Implementation: Test the recorded channel shape check on postgres'
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: the change is a test)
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: test code only)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** the test passes with `-tags postgres` against a local
Postgres 17 with `RELA_TEST_DATABASE_REQUIRED=1`, with `-tags sqlite` and on the
default build. golangci-lint is clean on the default, postgres and memorybackend
builds.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] ~~No security issues introduced~~ (N/A: test code only)
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
