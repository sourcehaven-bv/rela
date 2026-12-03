---
id: IMPL-NWW0NDK
type: implementation-checklist
title: 'Implementation: Kanban relation-column moves send a relations precondition'
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: client-only change; the server's handling of `preconditions.relations` is covered by the TKT-2VDVHF handler tests)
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

- [x] ~~Feature manually tested end-to-end~~ (Skipped: not tested by hand in a browser; covered by the component tests below)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (Skipped: covered by automated tests only)

**Verification Evidence:** `KanbanView.columnsFrom.test.ts`: a move sends
`preconditions.relations` from the GET; a move whose stored edge changed sends
no PATCH. `KanbanView.test.ts`: a property move on a row without tokens sends no
`preconditions` key. All 188 kanban tests, `vue-tsc` and eslint (no errors) pass
locally.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
