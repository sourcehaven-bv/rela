---
id: IMPL-P6P9Z4H
type: implementation-checklist
title: 'Implementation: Leave stored values out of migrate data output'
started: "2026-12-20"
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

- [x] ~~Using fixture builders or factories for test data~~ (N/A: one seeded entity via the existing migrateTestServices helpers)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** `go test ./internal/cli -run 'TestMigrateData_(OutputHides|ShowValues)'`
passes: the command runs end to end over a real temp project for
`convert`, `canonicalize_dates` and a failing `lua:` step, in dry run and with
`--apply`, and the stored value appears only with `--show-values`.
`go test ./internal/datamigration/ ./internal/cli/` and golangci-lint on both
packages pass.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
