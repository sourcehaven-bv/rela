---
id: IMPL-TAS0IZ7
type: implementation-checklist
title: 'Implementation: uihost: Watch accepts the callers _events accepts'
started: "2026-12-04"
completed: "2026-12-04"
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

- [x] Using fixture builders or factories for test data (`newWatchEnv`, `ticket1`, `watchContext`)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: the edge cases are refusals inside the server; covered by tests)

**Verification Evidence:**
- AC 1: `TestWatch_AnonymousInOpenModeIsLive` (real router, open mode): first
round 200, a write gives a round with `detail` and the new title.
- AC 2: `TestWatch_AnonymousRefusedWhereEventsRefuses`: 401 on `_events` and
on the watching UI route, with the JWT gate and with a declarative ACL.
- AC 3: `TestWatch_Refusals` (no edge, stale edge, no stash).
- AC 4: DEC-QN21QLD, section on the watch seam, states the rule, the caps
and the accepted open-mode gantt limit.
- AC 5: `TestWatch_ConcurrentRoundReadsAreBounded` (fails with the bound
removed: a read runs with every slot taken; also pins a watch that ends
while its read waits), `TestWatch_AnonymousSkipsIdentityCap`.
- End to end: during the Halyard port (D22 of its review log) two browsers
on a project in open mode with no sign-in; a write in one reached the other open
page within a quarter second; before the change every stream ended as static.
- `go test -race -run 'TestWatch_|TestUILoopback|TestLiveGantt'
./internal/httpapi` passes; `go run ./tools/commentbody` is clean.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
