---
id: IMPL-9LTKNHY
type: implementation-checklist
title: 'Implementation: Sync merge: merge rows properties by row key'
started: "2026-12-05"
completed: "2026-12-05"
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

**Verification Evidence:** `TestMerge_Rows` covers criteria 1-8 (16 cases,
`row`/`rows` builders), `TestCanonical_Rows` criterion 9, `TestEqualDigest_Rows`
Equal/Digest agreement, `TestMerge_RowsConflictSides`, `TestMerge_RowsNoBase`.
End to end through Lua: `TestSyncMerge_Rows` runs `rela.sync.merge` on a rows
field and checks write, push and the row conflict. `TestParse_Errors/rows_field`
pins the remotesync refusal. All pass.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
