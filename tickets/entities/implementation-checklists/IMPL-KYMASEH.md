---
id: IMPL-KYMASEH
type: implementation-checklist
title: 'Implementation: Harden per: entity row picking'
started: "2026-12-12"
completed: "2026-12-12"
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
- TestCheckRule_LockedRowsReportedNotJudged fails with the locked split disabled and passes with it: the locked row is never judged and is reported as not checked.
- TestPerEntity_LockedPrimeJudgesReadableFace: a locked adopted face is skipped and the concept face judged.
- TestPerEntity_FallbackToFamilies: an unscoped faced type is judged once, on its first declared face.
- TestNewEntityRowPicker: a trivial families scope over a faced schema, an unset scope and a nil schema are refused; a faceless schema with trivial scopes is accepted.
- TestAnalyzeValidations_PerEntityGated: on gated MCP, a draft-only reader gets POL-1@draft only.
- An alias-typed row never reaches a rule (AppliesToType matches canonical names), so the alias case stays covered by the store.EntityRows unit test.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
