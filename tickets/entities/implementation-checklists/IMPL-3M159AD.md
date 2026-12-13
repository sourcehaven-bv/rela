---
id: IMPL-3M159AD
type: implementation-checklist
title: 'Implementation: Conditional read, update and delete grants: when: on a role''s verb entries'
started: "2026-12-13"
completed: "2026-12-13"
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

**Verification Evidence:**

`pkg/relaserver` `TestRowGrants_HTTPReads` and `TestRowGrants_HTTPWrites` start
the real server on project files and act as four kinds of user.

| Criterion | Evidence |
| --- | --- |
| 1, 2, 7, 8. Lists, totals, search, GET, gantt and roll-ups | `TestRowGrants_HTTPReads`; a hidden row gives the same 404 body as a missing one |
| 3, 4. Same verdict per backend and per face | store conformance suite (TKT-FUW942A) on memory, fs, sqlite and postgres |
| 5. Writes follow the stored row, 403 or 404 | `TestRowGrants_HTTPWrites`, `TestRowGrants_ReadAndWrite`, `TestRowGrants_RecheckedInTx` |
| 6. Field blocks count only where the role applies | `TestRowGrants_FieldBlocksNeedTheCondition`, `TestRowGrants_SearchScopeAgreesWithFieldVerdicts` |
| 9. Load errors | `TestRowGrants_Load`, `TestValidateACLPolicy_RowGrants` |
| 10, 11. Audit and reports | `TestAudit_A17_RowGrantPropertyWritable`, `TestAuditUnsetRowGrants`, `internal/aclmap/rowgrant_test.go` |
| 12. Fixed store calls per page | `TestQueryBudget_ListPageRowGrantsIsSizeIndependent` at 10 and 50 rows |

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
