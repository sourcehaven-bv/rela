---
id: IMPL-WWW753L
type: implementation-checklist
title: 'Implementation: Several-types read takes types and an id set instead of a list'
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
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: the cases name the fixture ids they expect)
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no interpolated values)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: the test compares ids and totals)

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: no answer changes and no route sets an id set)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: covered by the test)

**Verification Evidence:** the existing `TestMultiTypeList_*`, page scope and
query budget tests pass unchanged. With the guard in `pushdownPlan` removed,
`TestMultiTypeList_NarrowedByIDs` fails: the store path returns all 6 readable
rows instead of 3.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
