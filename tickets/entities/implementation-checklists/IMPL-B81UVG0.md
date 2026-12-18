---
id: IMPL-B81UVG0
type: implementation-checklist
title: 'Implementation: List group colours accept shades and palette colours'
started: "2026-12-16"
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

- [x] ~~Using fixture builders or factories for test data~~ (N/A: small config literals via groupColorConfig helper)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
Ran rela-deck against this branch (go.work) on the data-entry prototype with a list grouped by status: `open: red/700`, `in-progress: brand` (palette.colors), `resolved: green`. `/api/v1/_config` served classes kit-red-700, custom-brand, badge-green. In dark mode the dots computed to rgb(245,153,153) (red/700 mirrored to red/200), rgb(95,210,184) (brand dark value) and the bare green. Unknown name, unknown shade, purple shade and an undefined palette name are covered by TestValidateListGroupColors.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
