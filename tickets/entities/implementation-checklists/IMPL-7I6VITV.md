---
id: IMPL-7I6VITV
type: implementation-checklist
title: 'Implementation: Add pkg/uihost and switch dataentry to it'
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

- [x] ~~Using fixture builders or factories for test data~~ (N/A: small literal fixtures)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: refactor; router-level tests serve the UI through NewRouter)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
go list shows internal/dataentry and uiconfig import only pkg/**. TestRouter_UIAPIRouteRunsBehindACL, TestCustomFiles_RootedAtCustom, TestSchemaSummary, TestShellOrHeadless pass. Tests pass on default, headless (dataentry, rela-server) and sqlite tags.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
