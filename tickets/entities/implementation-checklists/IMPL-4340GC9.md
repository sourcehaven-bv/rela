---
id: IMPL-4340GC9
type: implementation-checklist
title: 'Implementation: Harden S3 attachment GC and uploads'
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

**Verification Evidence:** Against MinIO RELEASE.2025-10-15T17-29-55Z (Homebrew) and
local PostgreSQL: s3blob suite (79% coverage) including a wrong SHA-256
refused by the bucket, DeleteMany over 1003 keys and an invalid key refused
before any request, List with `before`; pgstore
`TestCollectGarbageLeavesRecentObjects` (1: min age),
`TestCollectGarbageBatchesAndSkipsLockedObjects` (2: 250 orphans, 3 delete
requests, a writer-held object counted busy and collected on the next run),
`TestS3MigrationAndGarbageCollection` (end to end incl. erase), and the
existing blob, concurrency and sweep tests; tenant and cli packages pass;
s3cfg parses and rejects `RELA_S3_GC_MIN_AGE`.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
