---
id: IMPL-BMJJCU9
type: implementation-checklist
title: 'Implementation: Copy guard runs named validation rules and explains a refusal'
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

Demo: the worlds prototype with a Lua rule `policy-ready` (owner set, at least
one `implements` edge) under `publish`'s `guard.validations`, served by
rela-deck built against this branch.

- `POST /_copies/publish` on a bare draft returned 422 `copy_guard_failed`
with the two messages; no published face was written.
- In the browser, pressing Publish opened a panel at the button listing both
messages.
- After setting the owner and adding the edge, Publish wrote the published
face and the page landed on it.
- Unit and integration tests cover refusal, pass, checker error, no rules,
fail-closed without a checker, offers not running rules, and hidden entities
left out of the messages.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
