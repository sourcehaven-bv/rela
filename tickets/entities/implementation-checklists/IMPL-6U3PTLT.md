---
id: IMPL-6U3PTLT
type: implementation-checklist
title: 'Implementation: Placeable Search and Analysis sidebar entries'
started: "2026-11-29"
completed: "2026-11-29"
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

- [x] ~~Using fixture builders or factories for test data~~ (N/A: tests reuse the existing installSpacesConfig and testMetamodel fixtures; no new builder needed)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** rela-server on a copy of examples/todo-app with an
`analysis: true` entry in a Tools group: /api/v1/_sidebar returned
hidden_builtins [search, analysis] (the example already places Search), and
Tools › Checks linked to /analyze. In the browser the pinned band was gone and
Checks showed under Tools.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
