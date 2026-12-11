---
id: IMPL-DFZZYII
type: implementation-checklist
title: 'Implementation: Lists that show several entity types'
started: "2026-12-11"
completed: "2026-12-11"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code (dataentryconfig/multitype_test.go: 16 config errors, abstract expansion, condition ids; conditionlint/multitype_test.go)
- [x] Integration tests written (test full flow, not just units) (httpapi/multitype_list_test.go through the handler with a real ACL; golden corpus cases list-rows-* through the full router for four principals)
- [x] Happy path implemented
- [x] Edge cases from planning handled (ties across types, empty type, page past the end, page past the window, integer overflow of the window, type without read grant, field hidden on one type, no bound request)
- [x] Error handling in place (errors surfaced, not swallowed) (400 invalid_page, 400 for refused params and unshared properties, 400 on the type-keyed read of a multi-type list)

## Test Quality

- [x] Using fixture builders or factories for test data (newMultiTypeListApp, multiTypeFixture)
- [x] No hardcoded values in assertions when object is in scope (reference order derived from multiTypeFixture)
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end (golden corpus: GET /api/v1/_lists/everything/rows through the router; totals admin 10 = 6 tickets + 4 people, viewer 7, outsider 0)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified (refused params and deep pages in TestMultiTypeList_RefusedRequests)

**Verification Evidence:** TestMultiTypeList_MatchesReference compares every
page for three sorts and five page sizes with one reference order over all rows.
TestQueryBudget_MultiTypeListPageIsSizeIndependent pins 8 store calls at 10 and
50 rows and equal rows over a small and a large store. Full internal/httpapi
suite passes.

## Quality

- [x] Code follows project patterns (check similar code) (per-type ids follow ActionConditionID; the route reuses listPage, wireListRows and setListHeaders)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced (each type read under the caller's gate; composite condition ids fail closed; window bound checked before multiplying)
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
