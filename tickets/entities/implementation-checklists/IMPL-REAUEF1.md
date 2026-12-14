---
id: IMPL-REAUEF1
type: implementation-checklist
title: 'Implementation: CalDAV answers reveal whether a guessed hidden value is right'
started: "2026-12-14"
completed: "2026-12-14"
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
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: the tests send literal iCalendar lines)
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: the tests send each request through the full HTTP router)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**

- `TestCalDAV_HiddenValueIsNotGuessable` sends one request against rows that
differ only in the hidden value. Without the fix it fails for the text, the due
date, the priority, the status and the completion time.
- `TestCalDAV_ServedTodoRoundTripsWithHiddenFields` gets a to-do and puts it
back, unchanged and with a new title, for five hidden properties. Without the fix
it fails for a hidden status and a hidden completion time.
- `TestCalDAV_ResentInventedCompletionTime`,
`TestCalDAV_ChangedPriorityInAnOverlappingBucket` and
`TestCalDAV_ReopenWithoutCompletionTime` cover the cases from the reviews.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
