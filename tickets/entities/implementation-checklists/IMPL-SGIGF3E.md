---
id: IMPL-SGIGF3E
type: implementation-checklist
title: 'Implementation: Rows: stable row keys and row-level patch operations'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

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

- [x] ~~Feature manually tested end-to-end~~ (N/A: API-only change; covered end to end by the HTTP handler tests)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** TestRowOps, TestRowOps_ConcurrentDifferentRows
(-race), TestRowOps_FieldGateRefuses, TestRowOps_MaxStillEnforced,
TestRowKeys_AssignedOnChangeOnly, TestRowsValue key cases, TestRowsPatchOps,
TestRowsPatchOpsIfMatchStale all pass; entitymanager suite passes under -race;
dataentry, metamodel, entity, rollup, mcp, lua suites pass.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
