---
id: PLAN-N2HQEUF
type: planning-checklist
title: 'Planning: Test transform read paths through the export API'
started: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: httpapi tests for an entity export whose transform lists `sandbox.read`. Out: production code changes.

**Acceptance Criteria:**
1. An export with a transform that copies a listed project file returns that file.
2. An export whose listed path is missing returns 500 with a body that names no path.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: test-only change)
- [x] ~~Searched for existing libraries~~ (N/A: test-only change)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations~~ (N/A: test-only change)
- [x] ~~Reviewed relevant rela concepts~~ (N/A: test-only change)

**Research Doc:** N/A

**Existing Solutions:** `newExportApp`, `exportEntity` and `requireCp` in `internal/httpapi/export_test.go`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] ~~Alternatives considered~~ (N/A: test-only change)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Reuse `newExportApp`, publish a metamodel with a `cp {project}/templates/pdf/header.txt {out}` transform, and point `exportHandler.projectRoot` at a temp dir.

**Files to modify:** `internal/httpapi/export_readpaths_test.go` (new).

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] ~~Input validation approach defined~~ (N/A: no new input)
- [x] ~~Security-sensitive operations identified~~ (N/A: test-only change)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** None new.

**Security-Sensitive Operations:** None new. The negative test pins that the error body names no path.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** Criterion 1: `TestExport_Entity_ReadsListedProjectFile`. Criterion 2: `TestExport_Entity_MissingReadPathFailsWithoutDetail`.

**Edge Cases:** Missing path. The engine tests already cover the other resolution cases.

**Negative Tests:** Missing listed path.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** None; the tests skip where `cp` is unavailable.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: test-only change)
- [x] ~~Docs-checklist will be created~~ (N/A: chore)

**Documentation Impact:** N/A

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: test-only change, no design)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review)

**Design Review Findings:** None
