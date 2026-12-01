---
id: IMPL-9NR3TEZ
type: implementation-checklist
title: 'Implementation: Week grid for hour entry over records'
started: "2026-11-30"
completed: "2026-11-30"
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
- `e2e/tests/record-grid.spec.ts` drives the built server on
`examples/record-grid` in Chromium: enter with a decimal comma, edit, clear and
paste a 2x2 block, each checked after a reload. Passes.
- `GridView.test.ts`: Enter plus blur gives one append (fails with the queue
removed); a 409 re-reads the day and shows the other value; Enter saves over it
with the new revision; Escape takes it.
- `recordstest` OwnerSet and OwnerSetRejectsBoth pass on filerecords, SQLite
and PostgreSQL; `TestOwnerSetQueryBudget` pins one statement per page;
`TestListOwners_OneStoreReadPerPageAndTruncates` pins the page count, the 5000
cap and that a hidden owner never reaches the store.
- `TestValidateGrids` covers each config error; the example validates.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
