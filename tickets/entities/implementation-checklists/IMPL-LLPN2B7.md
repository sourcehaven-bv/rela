---
id: IMPL-LLPN2B7
type: implementation-checklist
title: 'Implementation: Per-transform read-only project paths in the sandbox'
started: "2026-12-12"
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

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
- `rela render` on macOS with a `cat {project}/templates/pdf/header.txt {in}`
  transform: output holds the header and the entity body.
- A transform running `sh -c "echo x > {project}/templates/pdf/header.txt"`
  failed with "Operation not permitted"; the file was unchanged.
- `rela validate` reports "transform read paths are valid", and a missing
  path as an error (projectsetup test).
- Linux-only cases (read outside the list fails, no carry-over between runs)
  run under bubblewrap in CI; they skip on macOS.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
