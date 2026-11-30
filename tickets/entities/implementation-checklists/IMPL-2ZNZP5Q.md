---
id: IMPL-2ZNZP5Q
type: implementation-checklist
title: 'Implementation: Edit this page links on the docs site'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: site/ has no Python test setup; the hook is 15 lines, verified by building the site)
- [x] ~~Integration tests written~~ (N/A: verified by a full `mkdocs build --strict` and a link check, below)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: no automated tests)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: no automated tests)
- [x] ~~Only specifying values that matter for the test~~ (N/A: no automated tests)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no automated tests)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no automated tests)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** `just site` (mkdocs build --strict) passes. schema
links to docs-project/entities/guides/GUIDE-schema.md,
scenarios/course-curriculum to SCN-course-curriculum.md,
tutorials/record-collection-tutorial to tutorials/record-collection/manual.md,
examples/ticket-tracker-manual to
prototypes/data-entry/manual/tickets-manual.md, transforms to
docs/transforms.md. All 48 distinct edit links resolve to existing files.
Landing and 404 pages have no link. `source_path` returns None for the old
header without a path.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
