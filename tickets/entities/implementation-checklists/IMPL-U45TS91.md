---
id: IMPL-U45TS91
type: implementation-checklist
title: 'Implementation: uihost: in-process API and live-watch seams for UIs'
started: "2026-12-03"
status: done
completed: "2026-12-03"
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: an internal Go seam with no UI or route of its own; the router-level tests drive it end to end through httptest servers)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
- AC1: `TestUILoopback_ServesCallerGrants` compares loopback and direct GETs as alice (tickets visible, document 404).
- AC2: `TestUILoopback_RefusesOuterMuxCallers` (header, JWT and open-ACL modes; Mount handler and background context both 401 `api_edge_required`); `TestRequireAPIEdge` shows the handler below never runs.
- AC3: `TestUILoopback_RefusesStaleMark`, `TestRequireAPIEdge/stale_mark`.
- AC4: `TestUILoopback_Routes` (`_events`, the UI's own route, `/static/`, `/api/halyard/x` 404; `_sidebar` 200).
- AC5: `TestUILoopback_BodyCap`; `TestUILoopback_CancelledContext`.
- AC6: `TestWatch_Refusals` (no edge, no or unknown principal, expired, bad path, bad key, duplicate key, over 16), `TestWatch_RefusesOverIdentityCap` (64 across streams).
- AC7: `TestWatch_RoundsResolveIdentityAfresh` (a write gives a round with the key and a 200; removing the member-of relation gives a round whose API read is 404).
- AC8: `TestWatch_EndsWithContext` (hub connection removed), `TestWatch_EndsOnConfigChange`, `TestWatch_EndsAtCredentialExpiry`.
- Existing `TestLive_*` pass after the `handlePut` validation moved to `liveTargets`; `-race -count=5` run.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
