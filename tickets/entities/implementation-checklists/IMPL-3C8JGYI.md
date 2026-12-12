---
id: IMPL-3C8JGYI
type: implementation-checklist
title: 'Implementation: Changeset store for proposals'
started: "2026-12-12"
completed: "2026-12-12"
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: no caller yet; the store is exercised end-to-end by the conformance suite against both backends)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
- `go test -race ./internal/proposals/...` with `RELA_TEST_DATABASE_URL` set to a
local PostgreSQL 18: kvproposals and pgproposals pass `proposalstest.RunAll` and
`RunConcurrency`; pg adds schema isolation, the store-wide cap with an expiring
row, and two pools contending for one claim.
- `go test ./internal/store/pgstore -run 'TestMigration|Status'`: migration 0056
replays idempotently.
- AC1-6 map to: RunAll (1, 2, 5), RunConcurrency (3, 4), TestSchemaIsolation (6).

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities: the state machine is one set of Apply
functions both backends call.
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
