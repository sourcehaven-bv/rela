---
id: IMPL-04BDDFB
type: implementation-checklist
title: 'Implementation: Relation write grants narrow when a role with a relations: block is added'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code (relation_union_test.go: per-operation table, every-face test, ceiling test, monotonicity over all 256 role subsets)
- [x] Integration tests written (test full flow, not just units) (TestPolicyResolver_RelationCreate_UnionLiftsRestriction drives the _relations wire shape and the create POST)
- [x] Happy path implemented
- [x] Edge cases from planning handled (failing when:, conferred role, read-only role, relation_grants holder, face-limited role, client ceiling)
- [x] ~~Error handling in place~~ (N/A: pure verdict fold, no error paths added)

## Test Quality

- [x] Using fixture builders or factories for test data (newRelUnionWorld, relUnionRows)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: covered by the data-entry handler test; no UI change)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified (new tests fail on develop and pass with the fix)

**Verification Evidence:**
Ran the TestRelationUnion_* tests and the data-entry test against develop's
resolver: all fail. With the fix: all pass, plus `go test ./internal/...`.

## Quality

- [x] Code follows project patterns (check similar code) (mirrors the field-side union in fieldVerdicts)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced (threat model in BUG-826XOX; the base write gate is unchanged and lifts honour the client ceiling)
- [x] ~~No silent failures~~ (N/A: no error paths added)
- [x] No debug code left behind
