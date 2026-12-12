---
id: IMPL-40P3AIK
type: implementation-checklist
title: 'Implementation: Answer the read paths'' per-type row gate in one store call'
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: internal read-path change with no UI; covered by the httpapi router golden tests, which run requests end to end)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
- Budget tests: TestRowGate_OneStoreCallForEveryType and TestRowGate_ScaleFree (visibility), TestRowGate_HTTPAPIOneStoreCall (httpapi), TestPrimeRowRefs_OneStoreCall (affordances), TestReadableFacesByType_FailedBatchKeepsFixedTypes (acl).
- The visibility budget test fails when the batch branch of RowVerdictsByType is disabled.
- The 53 httpapi golden files change only the reads and breadth lines; no request's total store calls went up.
- `go test ./...` passes except the rela-desktop chrome test, which needs a built frontend.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities: `RowVerdictsByType` and `Unanswered` replace eight per-type loops
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
