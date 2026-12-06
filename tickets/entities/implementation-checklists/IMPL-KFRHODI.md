---
id: IMPL-KFRHODI
type: implementation-checklist
title: 'Implementation: S3 object storage for attachment bytes (postgres)'
started: "2026-12-04"
completed: "2026-12-04"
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

**Verification Evidence:** Built `rela` with `-tags postgres` against local
PostgreSQL 18 and MinIO. Attached two files to the database, enabled S3,
attached a third (went to S3), ran `db blobs migrate --to s3` (2 moved), `gc
--dry-run` and `gc` (0 deleted while referenced), `migrate --to db` (3 moved,
SHA-256 of table bytes equal to the source files), `gc` (3 deleted). With
RELA_S3_BUCKET unset, `gc` fails with a clear message. pgstore suite (full,
incl. conformance and migration tests), tenant, appbuild, relaserver, attachment
and fsimport tests pass with postgres; s3blob tests pass against MinIO. The GC
race test fails 5/5 with the protocol disabled and passes 10/10 under -race with
it.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
