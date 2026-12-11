---
id: IMPL-7SNB9M6
type: implementation-checklist
title: 'Implementation: Make rela-server headless'
started: "2026-12-11"
completed: "2026-12-11"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: no new code; archguard tests updated to the tag sets that remain)
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: no new error paths; rela-server main lost its only one)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: no new tests)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: no new tests)
- [x] ~~Only specifying values that matter for the test~~ (N/A: no new tests)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no new tests)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no new tests)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
- Built `rela-server` with no SPA build present and ran it on a copy of
`examples/todo-app`: `/` answers the headless text, `/static/` 404,
`/api/v1/_schema` 200, and no deprecation line is logged.
- `go list -deps ./cmd/rela-server` with no tag, `postgres` and `sqlite` lists
no `internal/dataentry` package.
- `go test` passes for internal/dataentry, internal/httpapi, pkg/...,
internal/archguard and internal/cli; `just arch-lint`, golangci-lint on the
changed packages, markdownlint on the changed files and actionlint (no new
findings) are clean.
- The release and staging checks run on the next snapshot or tag build.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
