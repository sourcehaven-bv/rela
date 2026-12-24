---
id: IMPL-3FU377O
type: implementation-checklist
title: 'Implementation: A roll-up condition over the relation depth cap is cut off silently'
started: "2026-12-23"
completed: "2026-12-24"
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: no caller goes above the cap, so no command or page reaches it; the conformance cases call the stores directly)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**

- `storetest` case `condition_depth` runs Require, PickRequire, along,
siblings (parent and sibling) and leaf on every backend. A condition at the cap
is answered; one above it is an `ErrInvalidQuery`.
- SQLite failed the over-the-cap case before the fix and passes after it.
- memstore, fsstore, visibility, sqlitestore and pgstore (PostgreSQL 18) pass.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
