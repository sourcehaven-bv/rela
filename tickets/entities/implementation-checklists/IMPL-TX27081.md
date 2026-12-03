---
id: IMPL-TX27081
type: implementation-checklist
title: 'Implementation: Markdown fields in declarative webhooks'
started: "2026-12-01"
completed: "2026-12-01"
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

- [x] ~~Using fixture builders or factories for test data~~ (N/A: tests use the existing newHookTestApp and table configs)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** Ran rela-server from this branch on a temp project
with a `mail` hook (`markdown: [body.body_text]`). A POST whose body_text held a
`---` fence, a heading, a NUL and a list created BER-001: title flattened to
"Nieuws brief", status stayed "new", NUL removed, line breaks kept. Changing the
title template to `{{body.body_text}}` made the server refuse to start with
"create_if_missing.properties.title may not use markdown reference". Unit and
route tests cover the other refusals.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
