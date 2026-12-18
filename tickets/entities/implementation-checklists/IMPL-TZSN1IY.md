---
id: IMPL-TZSN1IY
type: implementation-checklist
title: 'Implementation: CI skips most postgres-tagged tests outside the store'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: the change is to tests and CI)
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

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**

- The commands of both changed CI steps pass locally, copied from `ci.yml`, on
Postgres 17 with 100 connections. The five untagged suites had no skips. The
wiring step used at most 54 connections.
- `TestPostgresTestsRunInCI` fails on the old workflow. It named the skipped
packages, and also `internal/tenanthost`, `internal/apptest` and `pkg/reladocs`.
- The sandbox on the `ubuntu-26.04` runner is only checked in CI.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
