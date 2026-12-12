---
id: IMPL-U8LHJH6
type: implementation-checklist
title: 'Implementation: ACL grant related() refuses faced rows'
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: authorization logic with no UI change; covered by resolver, search-agreement and store conformance tests)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: edge cases are unit tests; see evidence)

**Verification Evidence:**
- AC1: TestResolver_RelatedOnNamedFace (related and unrelated ids on draft
and published faces); TestFieldVerdicts_FacedCharacterization (P-2 secret shows
on both faces through an inherited owner role).
- AC2: TestResolver_RelatedOnNamedFace asserts one bind with each id once.
- AC3: TestSearchFieldScope_AgreesWithFieldVerdicts iterates the faced pages,
including the related() grant held through role_relations; storetest
runFacedFieldScope runs Related over faced rows on every backend (pgstore in
CI).
- AC4: TestResolver_RelatedDeniesWhenUnanswerable keeps the historical and
bind-error cases.
- affordances, flowcfg, visibility, acl, search, mcp, entitymanager,
httpapi, appbuild and archguard pass locally.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
