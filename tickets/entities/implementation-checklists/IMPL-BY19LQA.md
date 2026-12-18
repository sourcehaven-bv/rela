---
id: IMPL-BY19LQA
type: implementation-checklist
title: 'Implementation: Run the remaining backend-agnostic tests on postgres'
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: the change is test code)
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

**Verification Evidence:** against a local Postgres 17 cluster with
`RELA_TEST_DATABASE_REQUIRED=1`: `go test -race` of the converted tests passes
with `-tags postgres`, `-tags sqlite`, `-tags memorybackend` and on the default
build. `go test -p 1` of `./internal/appbuild/... ./pkg/relaserver/...
./internal/archguard/...` passes on the default, sqlite and postgres builds.
golangci-lint is clean for the two packages on all four tags.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] ~~No security issues introduced~~ (N/A: test code only)
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
