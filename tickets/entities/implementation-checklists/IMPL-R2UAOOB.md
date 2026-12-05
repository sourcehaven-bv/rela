---
id: IMPL-R2UAOOB
type: implementation-checklist
title: 'Implementation: Live wakes for records, comments, piles and git'
started: "2026-12-05"
completed: "2026-12-05"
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
- [x] ~~Edge cases manually verified~~ (N/A: server-side edge cases; covered by tests)

**Verification Evidence:**
- AC 1: `TestLiveRoutes_CommentWriteFramesReadersOnly` and `TestLiveRoutes_PileWriteFramesItsOwnerOnly` (real router and services: the writes frame only through the new wakes, and not a subscriber who cannot read or does not own the thing); `TestLiveRoutes_RecordWriteWakesItsTypeOnly`.
- AC 2: the refused comment write in `TestLiveRoutes_CommentWriteFramesReadersOnly` leaves no pending wake.
- AC 3: `TestLiveRoutes_WokenRoutesTakeSafetyTurns` (heavy ones excluded).
- AC 4: `TestParseLivePath`.
- `go test ./internal/httpapi/... ./internal/records/... ./internal/comments/... ./internal/piles/... ./internal/wakeup`, golangci-lint, arch-lint, comment gates.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
