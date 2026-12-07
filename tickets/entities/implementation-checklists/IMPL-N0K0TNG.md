---
id: IMPL-N0K0TNG
type: implementation-checklist
title: 'Implementation: Split data-entry.yaml into shared and per-UI sections'
started: "2026-12-07"
completed: "2026-12-07"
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: covered by the load test through httpapi.loadConfig and the Configure save tests over real files)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
1. `TestLoadConfig_OldUISectionsServeUnchanged`: an old-layout file serves the same `quick_entry` and `app.about` on `/api/v1/_config`; migration tests cover detect, apply, idempotence, comments, conflicts, nulls and non-map targets.
2-4. `dataentryconfig` validation tables through the pure function: a bad
`ui.deck.quick_entry` names `ui.deck.quick_entry`; `ui.sail` passes with a
warning; bad UI names are refused.
2. Conflict cases leave the document byte-identical and validation refuses the old key with a merge hint.
Configure: `TestSave_OldUILayoutWritesUIDeck`,
`TestSave_OldUILayoutChangedOnDiskConflicts`, allowlist tests. Each negative
test was checked by removing its guard.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
