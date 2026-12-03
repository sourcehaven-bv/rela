---
id: IMPL-Y1VX9M7
type: implementation-checklist
title: 'Implementation: Halyard UI S3: kanban board lens'
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: halyardui may import only pkg; full flow verified manually against rela-halyard below)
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
- [x] Edge cases manually verified

**Verification Evidence:** rela-halyard on a copy of the tickets project,
/kanban/ticket_board with board caps: board@1 with lanes Backlog 351, Ready 4,
In Progress 1, Done 824, Other 83 (statuses outside columns); 81 cards; drop
class per card; actions open, move, more. Move TKT-00QR1J to lane:ready with its
token: stored, file status ready. Move with a bogus token: refused stale on
/fields/status. PUT /_events subscription with the board's read path: 204.
Halyard stream is static without a named user (S1 design), so the live frame
itself is covered by S1's bridge tests.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
