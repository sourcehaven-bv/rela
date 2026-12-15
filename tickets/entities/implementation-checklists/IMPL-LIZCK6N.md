---
id: IMPL-LIZCK6N
type: implementation-checklist
title: 'Implementation: Pile keeps one item per entity and content state in the flows guide'
started: "2026-12-15"
status: done
completed: "2026-12-15"
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: wording fix in one guide, no code change)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: wording fix in one guide, no code change)
- [x] Happy path implemented
- [x] ~~Edge cases from planning handled~~ (N/A: wording fix in one guide, no code change)
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: wording fix in one guide, no code change)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: wording fix in one guide, no code change)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: wording fix in one guide, no code change)
- [x] ~~Only specifying values that matter for the test~~ (N/A: wording fix in one guide, no code change)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: wording fix in one guide, no code change)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: wording fix in one guide, no code change)

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: wording fix in one guide, no code change)
- [x] ~~Each acceptance criterion verified with test scenario from planning~~ (N/A: wording fix in one guide, no code change)
- [x] ~~Edge cases manually verified~~ (N/A: wording fix in one guide, no code change)

**Verification Evidence:**
<!-- Document what you tested and the results -->

## Quality

- [x] Code follows project patterns (check similar code)
- [x] ~~Checked for DRY opportunities~~ (N/A: wording fix in one guide, no code change)
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: wording fix in one guide, no code change)
- [x] No debug code left behind
