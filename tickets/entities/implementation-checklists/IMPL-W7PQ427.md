---
id: IMPL-W7PQ427
type: implementation-checklist
title: 'Implementation: Guide: typed TypeScript client from the OpenAPI spec'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code (internal/openapi/clientgen_test.go)
- [x] Integration tests written (golden OpenAPI wire files updated in internal/dataentry)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] ~~Error handling in place~~ (N/A: no new error paths)

## Test Quality

- [x] Using fixture builders or factories for test data (clientGenSpec)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects~~ (N/A: no interpolation)
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** rela-server on a copy of
tutorials/project-management; openapi-typescript 7.13 + openapi-fetch. Before
the fix, tsc rejected a PATCH without title and a typed filter. After: create,
PATCH, filtered paging (3 pages of 2), 404 problem+json, operator filter via
querySerializer, invalid enum returns warnings. mkdocs build --strict passes.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities (partialSchema shared by PATCH body and response)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
