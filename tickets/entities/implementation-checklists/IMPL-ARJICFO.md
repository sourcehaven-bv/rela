---
id: IMPL-ARJICFO
type: implementation-checklist
title: 'Implementation: Run before-save hooks in the entitymanager write path'
started: "2026-11-30"
completed: "2026-11-30"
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

**Verification Evidence:** `go test ./internal/entitymanager/
./internal/dataentry/` pass, including `TestSaveHook_*`, `TestRunSaveHook_*` and
`TestWriteWriteRefused_Hook`. In a scratch project: create lower-cased an e-mail
(audit `created; hook:hooks/person.lua: email`), built a slug, and a refusal
returned `a done ticket needs a resolution`.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
