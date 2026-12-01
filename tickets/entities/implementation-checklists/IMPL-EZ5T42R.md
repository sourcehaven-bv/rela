---
id: IMPL-EZ5T42R
type: implementation-checklist
title: 'Implementation: Move apiwire to pkg/apiwire'
started: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: package move, existing httpapi suites cover the wire types)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: snapshot test has no fixtures)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: golden comparison)
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: golden comparison)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: golden comparison)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
Built and vetted on default, headless, sqlite and postgres tags. Snapshot test passes; adding a probe type to pkg/apiwire/v1 made it fail with the first differing line, then reverted. arch-lint, commentlint (./pkg) and commentbody clean. Full go test run.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
