---
id: IMPL-78F2OBO
type: implementation-checklist
title: 'Implementation: Batch the read check on relation endpoints in rename and delete'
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: internal query batching with no UI or API change; covered by the store conformance, acl and entitymanager budget tests)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
- Budget: `TestRename_EdgeVisibilityBudget` and `TestCascadeDelete_EdgeVisibilityBudget` record the same store calls at 10 and 50 relations, with one `MatchingFacesBatch` and no `MatchingFaces`. A mutation that gates per row fails them.
- Conformance: `BatchAnswersEachProbeLikeMatchingFaces`, `BatchOfManyProbes` (300 probes, two sqlite chunks) and the batch differential in `RunGraphDifferential` pass on memstore, fsstore, sqlitestore and pgstore (PostgreSQL 18). A mutation that tags every branch with probe 0 fails the pgstore differential.
- acl: `TestReadableFacesByType_*` compare with `ReadableFacesMany` per type and pin one store call; no Request fails closed.
- `hidden_write_errors_test.go` and the entitymanager suite stay green; httpapi golden files changed only in the store-call names, with equal totals.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
