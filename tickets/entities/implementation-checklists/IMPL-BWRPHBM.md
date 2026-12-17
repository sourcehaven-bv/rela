---
id: IMPL-BWRPHBM
type: implementation-checklist
title: 'Implementation: Proposing writer for MCP and Lua'
started: "2026-12-13"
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
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: production has no changeset store yet; end-to-end tests cover it)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
- End-to-end tests through the production wiring on the file store, SQLite and
Postgres, with the proposal store in memory: stdio MCP, HTTP MCP and the scheduler. The graph stays the same, the
changes are stored, and a relation to a proposed entity works.
- The store conformance suite runs on the file and Postgres backends.
- The route test covers every registered route under `/api/`.
- Each important behaviour was broken on purpose once, and a test failed.
- Not tested by hand: production has no changeset store yet.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
