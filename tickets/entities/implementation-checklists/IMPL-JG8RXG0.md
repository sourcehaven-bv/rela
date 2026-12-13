---
id: IMPL-JG8RXG0
type: implementation-checklist
title: 'Implementation: Cardinality finding states an incoming bound without an inverse id'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: all surfaces print the one method; the analysis test runs the checker end to end)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: the change adds no error path)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: plain struct table test)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: the sentence is the contract under test)
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: the sentence is the contract under test)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no property comparisons)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** On a sample project with `min_outgoing: 1` and
`min_incoming: 1` on one relation, `rela analyze cardinality` and `rela validate
--check cardinality` print two different sentences: `'cites' relation(s)` and
`'cites' incoming relation(s)`.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: no error path added)
- [x] No debug code left behind
