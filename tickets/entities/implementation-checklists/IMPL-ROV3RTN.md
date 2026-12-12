---
id: IMPL-ROV3RTN
type: implementation-checklist
title: 'Implementation: Validation rules that did not run are reported nowhere'
started: "2026-12-12"
completed: "2026-12-12"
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

On a scratch project with `then: ["count_relations(entity, 'parent')>=1"]`,
`rela validate` prints `validation rules: validation "needs-parent": then:
"count_relations(entity, 'parent')>=1" on "item": ... unknown property` and
`rela list item` refuses to open the project with the same message. With a
`due!=` rule and a Lua rule that raises, `rela analyze validations -o json`
exits 1, lists the violation in `details` and `{rule: broken-lua, kind: script,
entity_id: ITEM-001, message: "boom (line 1)"}` in `errors`. Every `schema.yaml`
in the repository passes `CheckRules`; the tickets project needed the typed
empty-value fix (`date!=`, `passed!=`).

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
