---
id: IMPL-WB2CH9A
type: implementation-checklist
title: 'Implementation: Extract the rela-deck repository with history'
started: "2026-12-11"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code (spa_contract fixture tests, TestUIStaysInRelaDeck, TestAbsent)
- [x] Integration tests written (test full flow, not just units) (golden fixture router with a stub UI; rela-deck CI runs its suites against the pinned rela)
- [x] Happy path implemented
- [x] Edge cases from planning handled (missing frontend baseline in commentbody; tests that read SPA files now use Go-written fixtures)
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: removal; new tests compare generated fixtures)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end (rela-deck builds and passes CI on its own; rela go test ./... passes)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
rela: go test ./..., arch-lint, commentbody (and -against origin/develop), ticket gates and `rela test` pass. rela-deck: CI on develop green (Test, Build, Lint, Frontend, E2E, Rela Tickets).

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
