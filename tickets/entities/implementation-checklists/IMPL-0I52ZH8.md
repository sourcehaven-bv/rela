---
id: IMPL-0I52ZH8
type: implementation-checklist
title: 'Implementation: Test the ACL checks that mutation testing found unguarded'
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: test-only change)

## Test Quality

- [x] Using fixture builders or factories for test data
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: test-only change; the mutants are the verification)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**

Each mutant was applied alone with `go test -overlay`:

| Mutant | Failing test |
|---|---|
| `ceilingcompile.go:419` `&&` to `\|\|` | `TestPermissions_AllowlistNeverGrants` (2 cases) |
| `rowgrant.go:58` `==` to `!=` | `TestRowGrants_EntryGrantsOnlyWhatItNames` (8 cases) |
| `rowroles.go:155` `\|\|` to `&&` | `TestRowGrants_EntryGrantsOnlyWhatItNames` (5 cases) |
| `rowroles.go:187` `==` to `!=` | `TestRowGrants_EntryGrantsOnlyWhatItNames` (5 cases) |
| `rowroles.go:189` `==` to `!=` | `TestRowGrants_EntryGrantsOnlyWhatItNames` (2 cases) |
| `rowroles.go:186` type check removed | `TestRowGrants_EntryGrantsOnlyWhatItNames` (1 case) |

Without a mutant `go test ./internal/acl` passes. golangci-lint reports 0 issues
on the package.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or patterns extracted to a helper / constant / type where it sharpens the contract (don't extract for its own sake; AGENTS.md "three similar lines is better than a premature abstraction" still holds)
- [x] No security issues introduced
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: test-only change)
- [x] No debug code left behind
