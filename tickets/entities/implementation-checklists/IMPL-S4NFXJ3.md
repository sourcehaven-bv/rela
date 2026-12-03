---
id: IMPL-S4NFXJ3
type: implementation-checklist
title: 'Implementation: Add pkg/relaserver and drop the Headless global'
started: "2026-12-01"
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

- [x] ~~Using fixture builders or factories for test data~~ (N/A: tests build a temp project dir and stub UI; no entity fixtures)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no interpolated entity values)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no entity properties compared)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
Built rela-server with and without the headless tag; the headless build logs "no web UI"
and serves /api/v1 while / returns 404. The UI build serves the SPA shell and the collab
relay. `go test ./...` passes; TestServerMainSubprocess, TestMain_UsageErrors,
TestNewUIOptions, TestHeadless_ServerWithoutUI, TestServer_WithUI, TestShellConfig cover
the new paths. forbid checks confirm the headless binary does not link internal/dataentry.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
