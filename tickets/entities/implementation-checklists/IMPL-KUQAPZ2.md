---
id: IMPL-KUQAPZ2
type: implementation-checklist
title: 'Implementation: Embedded rows v1: rows property kind, validation, search and roll-up'
started: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units): visibility roll-up gate over memstore; entitymanager decimal canonicalization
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
Scratch project with a recipe type, a rows property (max 2) and two rows roll-ups, using a rela built from this tree:
- `rela show` gives n=2 and total "500.5" over YAML rows.
- A Lua `update_entity` with 3 rows is refused: "Too many rows (at most 2 allowed)".
- A row without the required item is written with a soft warning.
- A float decimal cell is stored as text ("2.25").
- `rela analyze properties` is clean.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
