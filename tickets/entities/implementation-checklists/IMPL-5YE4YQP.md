---
id: IMPL-5YE4YQP
type: implementation-checklist
title: 'Implementation: Record the proposer in audit and version history'
started: "2026-12-13"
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: nothing can accept a proposal yet; tests drive it through the assembled services)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**

- AC1: `TestProposal_OnEveryAuditRecord`, `TestStamp_Proposal`, `TestProposal_Cleaned`, and the audit sink suites.
- AC2 and AC3: `RunSweepProposalTests` on sqlite and postgres, `TestSQLiteVersionsNameTheProposer`, `TestSQLiteRelationVersionsNameTheProposer`.
- AC4: `TestAutomationJobs_NameTheProposal`, and the trigger and cascade cases of AC1.
- AC5: `TestHistory_ProposedBy` in `httpapi` and `lua`, `TestRelationHistory_ProposedBy`, `TestProposalNote`, and the view tests of the entity history and the audit log. The relation history view has no test of its own.
- An upgraded database: `TestMigrateToProposalColumns`.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures: errors are returned; a stored proposal that cannot be read is only logged, so that history stays readable
- [x] No debug code left behind
