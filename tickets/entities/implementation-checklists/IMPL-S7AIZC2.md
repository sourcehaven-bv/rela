---
id: IMPL-S7AIZC2
type: implementation-checklist
title: 'Implementation: List rows carry per-field _versions'
started: "2026-12-03"
completed: "2026-12-03"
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

- [x] ~~Feature manually tested end-to-end~~ (Skipped: not tested by hand in a browser; the handler test runs list, PATCH and 412 through the real handlers, and the fake-vs-server contract test compares rows with the real server)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (Skipped: covered by automated tests only, see above)

**Verification Evidence:** `TestV1ListEntities_RowVersions` (row tokens match
GET; content token only with `include_content`; no relations token; stale token
gets 412). Per-role golden files show no token for a redacted property.
`KanbanView.test.ts` checks the move's precondition. CI passed on #208 (33
checks) and #213 (32 checks); both are merged.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
