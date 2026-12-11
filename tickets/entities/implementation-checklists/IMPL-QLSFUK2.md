---
id: IMPL-QLSFUK2
type: implementation-checklist
title: 'Implementation: Give every attachment upload its own object key'
started: "2026-12-09"
completed: "2026-12-09"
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
- [x] Edge cases manually verified

**Verification Evidence:** Against MinIO RELEASE.2025-10-15T17-29-55Z and local
PostgreSQL, under `-race`: the pgstore suite including
`TestConcurrentLateDeleteRemovesOnlyDeadKeys` (AC4: a delete that times out and
lands after a writer stored the same bytes removes only the dead key),
`TestWriterNeverRewritesAKey` (AC2), `TestCollectGarbageJudgesEachKey` (AC3,
legacy and malformed keys), `TestReservationNamesKeyDuringUpload`,
`TestExpiredReservationFailsTheWrite`, `TestObjectStorageInsideTx` (the lock
path skips as busy), `TestOlderBinaryWritesClearObjectGen` (trigger and check
constraint), `TestObjectStorageRoundTrip` (AC1), `TestBlobMigrationBothWays` and
`TestS3MigrationAndGarbageCollection` (AC5). Mutation checks: a constant gen
fails the AC2 and AC4 tests; a collector that ignores reservations fails the
reservation test. tenant and appbuild pass; the cli failures also occur on
develop (no `RELA_DATABASE_URL`).

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
