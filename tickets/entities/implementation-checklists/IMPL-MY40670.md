---
id: IMPL-MY40670
type: implementation-checklist
title: 'Implementation: Rows: single-row ops on the Lua, MCP and CLI write surfaces'
started: "2026-12-05"
status: done
completed: "2026-12-05"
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
- [x] Edge cases manually verified

**Verification Evidence:**
Scratch project with an `order` type and a `lines` rows property, built
`rela` from this branch:
- `rela update ORD-1 --rows` with two inserts, then update+remove: the file
holds the expected single row with key `a`, qty 7.
- `--rows` with an unknown key: `--rows: row operation cannot apply: ... no
row has key "zz"; nothing was written`, file unchanged.
- `rela script` with `values = {item = rela.sync.EMPTY}`: the cell is gone.
- `rela script` with an unknown key raises `update entity error: row
operation cannot apply: ...`.
- MCP: `TestHandleUpdateEntity_Rows` runs the handler against a real manager
and store.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
