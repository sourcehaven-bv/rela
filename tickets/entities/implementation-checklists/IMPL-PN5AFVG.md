---
id: IMPL-PN5AFVG
type: implementation-checklist
title: 'Implementation: Make the rendered body diff item-level and link-safe'
started: "2026-12-01"
status: done
completed: "2026-12-01"
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: pure function; HistoryView tests still pass and the component was checked in Storybook)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: pure rendering; no error paths)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: inline markdown strings are the clearest fixtures)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**

A demo page rendered 11 cases with the old line diff, the current diff and two
proposals. The `PolicyRevision` and `ListAndTableEdits` stories were checked in
Storybook: list inserts, renumbering, links, checkboxes, nested lists, headings
and table rows each show only the changed item or words.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: no error paths)
- [x] No debug code left behind
