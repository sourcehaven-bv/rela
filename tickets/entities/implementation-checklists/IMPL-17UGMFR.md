---
id: IMPL-17UGMFR
type: implementation-checklist
title: 'Implementation: Fixed notice on entity types and header on pages'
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
- Scratch project with `notice:` on a type: `rela schema entities` and `rela schema entity work_package` print `Notice: ...`; `-o json schema entity` carries `"notice"`.
- Same project with a padded notice: load fails with `entity "work_package" (schema.yaml:2): notice has leading or trailing spaces`.
- Tests: TestParse_EntityNotice, TestParse_VariantInheritsNotice, TestParse_AbstractNoticeChecked, TestToV1EntityType_Notice, TestSchemaTool_Notice, TestWriteResult_Notice, TestTypeNotice_AfterWarnings, TestPageScope_SidebarWire (page header); OpenAPI goldens and pkgapi snapshots regenerated; TestAllowlist_ClassifiesEveryKey passes.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — noticeOf shared by the create/update prefix and the convert result
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
