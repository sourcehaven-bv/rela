---
id: IMPL-4K97MA8
type: implementation-checklist
title: 'Implementation: Rows: editable form widget'
started: "2026-11-29"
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
- [x] Edge cases manually verified

**Verification Evidence:**
Ran rela-server on a demo project with a rows property (max 3: item required,
qty integer, unit enum). The detail page shows the table; clicking opens the
editor with a text, number and select per cell and "1 van 3 rijen". Adding an
empty row and leaving saved `[{item: flour, ...}, {}]` (checked over the API)
and showed "Row 2: item is required" at row 2. Remove, move and max are covered
by RowsWidget.test.ts; hard errors and pointers by rows_write_test.go.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
