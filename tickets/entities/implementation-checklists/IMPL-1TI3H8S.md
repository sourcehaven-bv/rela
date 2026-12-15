---
id: IMPL-1TI3H8S
type: implementation-checklist
title: 'Implementation: Run the remote MCP wiring tests on postgres'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Development

- [x] ~~Unit tests written for new code~~ (N/A: the change is test code)
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] Using fixture builders or factories for test data
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: no
assertion changed)
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no
assertion changed)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no
assertion changed)

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: test code only)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** on 2026-12-14, for `internal/dataentrywire` and
`internal/mcpwire`:

- `go test -race -tags postgres -p 1` passes on Postgres 17 with
`RELA_TEST_DATABASE_REQUIRED=1`.
- `go test` passes on the default build and with `-tags sqlite`.
- `TestPostgresTestsRunInCI` passes.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities: one helper replaces five copies
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
