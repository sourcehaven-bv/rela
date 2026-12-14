---
id: IMPL-4H4KV5T
type: implementation-checklist
title: 'Implementation: analyze all reports a clean run when rows could not be checked'
started: "2026-12-14"
completed: "2026-12-14"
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

- `TestAnalyzeAll_FormatsAgree` (clean, row not checked, violation, relation property, incomplete scan, both) and `TestAnalyzeAll_ProseKeepsReport`. The cases failed before the fix.
- The built binary on a small project: clean exits 0; an encrypted file gives status `error`, `validation_rows_not_checked: 1` and exit 1 in both formats; a file that does not parse gives status `error` and exit 2 in both formats, where the old binary panicked.
<!-- Document what you tested and the results -->

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
