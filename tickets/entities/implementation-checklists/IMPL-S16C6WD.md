---
id: IMPL-S16C6WD
type: implementation-checklist
title: 'Implementation: A create form can start a relation at the signed-in user'
started: "2026-12-24"
completed: "2026-12-24"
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: the web form in rela-deck does not read the endpoint yet; router tests cover this part)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: covered by the router tests)

**Verification Evidence:**

- `TestFormDefaults`: nine cases through the router, each for a flat form and a
form with steps. A missing, hidden and wrong-type default give the same answer.
- `TestFormDefaults_Requests`: unknown form 404, two sources 400, POST 400, also
  with a list.
- `TestFormDefaults_FailedRead`: a failed read of a fixed id is a 500; a failed
  read of the user leaves the default out.
- `TestValidateConfig_RelationDefault`: what the config refuses.
- `TestRelationDefault_WireHidesTheValue`: the API serves only `has_default`.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
