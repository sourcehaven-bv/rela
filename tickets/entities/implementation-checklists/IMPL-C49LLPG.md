---
id: IMPL-C49LLPG
type: implementation-checklist
title: 'Implementation: Run s3blob integration tests against MinIO in CI'
started: "2026-12-07"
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

**Verification Evidence:** Against a local MinIO RELEASE.2025-10-15T17-29-55Z
and PostgreSQL: s3blob suite passes at 76% coverage; `TestS3ConformanceAttachments`
and `TestS3MigrationAndGarbageCollection` pass under -race; both skip without a
DSN; `RELA_TEST_S3_REQUIRED=1` without an endpoint fails. The CI coverage
config (local-only lines dropped) passes with MinIO and the local one passes
without it. `go install` of the pinned tag builds in about 3 minutes cold.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
