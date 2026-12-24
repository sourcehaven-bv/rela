---
id: IMPL-Y2N0TJS
type: implementation-checklist
title: 'Implementation: Sequence property: assign readable numbers such as INV/2026/0042 on create'
started: "2026-12-21"
completed: "2026-12-22"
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
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: the exact number text is what these tests check)
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: building the expected number from the format would repeat the code under test)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: same reason)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**

"By hand" means built binaries on new projects, on Markdown files, SQLite and
Postgres 17. "By test" names an automated test, for cases that need a set clock,
an injected failure or two processes.

1. By hand, all three: HTTP creates gave `INV/2026/0001`, then `0002` and
`0003`. A Lua create gave `0004`.
2. By test: the yearly reset with a set clock and a time zone.
3. By test on SQLite and Postgres: `TestSequence_FailedCreateLeavesNoGap` and
`TestSequence_LateFailureLeavesNoGap`.
4. By hand, all three: `0002` was deleted and the next create gave `0003`. By
test for the highest number: `TestSequence_DeletedNumberDoesNotReturn`.
5. By test: two processes on one Postgres database gave distinct, consecutive
numbers.
6. By hand, all three: a create with a number and a change of a number were
refused, naming `number`. A title change kept the number, and a clone got its
own. On SQLite and Postgres, undo of a delete and restore of a purged entity
kept the number, and the next create did not reuse it. By test: a whole-entity
save, and a restore of a live entity. Difference from the plan: HTTP answers
403, not 422, because the field check runs first. Computed properties answer the
same way.
7. By hand, all three: a dry run returned no number and the next create had no
gap. By test: `TestApply_AssignsSequenceNumbers`.
8. By hand: four invalid declarations each failed the load, naming the property
(no `{number}`, `reset: year` without `{year}`, `{month}` with `reset: year`,
unknown time zone).
9. By hand on Markdown files and Postgres: three rows were numbered by date in
the period of that date, a row without a date was reported, and a second run
changed nothing. By test on date ties: `TestAssignSequence`.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
