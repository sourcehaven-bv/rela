---
id: IMPL-GQZKRSO
type: implementation-checklist
title: 'Implementation: Transition and trigger related() refuse faced rows'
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: engine logic with no UI change; covered by unit and wiring tests)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: edge cases are unit tests)

**Verification Evidence:**
- AC1: TestRelatedOnNamedFace enforce cases (both outcomes, faced rows).
- AC2: TestRelatedOnNamedFace primed page (one bind, each id once).
- AC3: TestProcess_TraversalOnNamedFace (fires only when unrelated).
- Copy-into-new refusal: TestNewEngine_RelatedRefusedAtLoad and
TestNewEngine_RelatedOnCopyLoads.
- flowcfg, affordances, entitymanager, projectsetup, mcp, httpapi, appbuild
and archguard pass locally.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
