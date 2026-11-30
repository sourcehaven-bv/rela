---
id: PLAN-8DHR6AI
type: planning-checklist
title: 'Planning: Rows: editable form widget'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: an editable `RowsWidget` (add, remove, move up/down, edit cells
with the per-field widgets, `max` shown and enforced); lifting `Writable=false`
for rows in `withSchemaReadOnly`; carrying rows on duplicate; a row pointer
(`/properties/<p>/<i>/<field>`) on hard errors and soft warnings so the form
shows each finding at its row; docs. Out: row keys and patch ops (TKT-U0M2FS1);
drag-and-drop reorder; collecting more than one cell finding per property (the
validator still stops at the first).

**Acceptance Criteria:**
1. A writable rows field opens as an editable table; Add appends an empty row,
Remove drops one, Up/Down swaps neighbours; the whole list is saved on commit.
Test: RowsWidget unit tests on emitted values.
2. Add is disabled at `max` and the bound shows as "n of max". Test: unit test.
3. Each cell renders the registry widget for its field def (number for
integer, select for enum, checkbox for boolean, date for date). Test: unit test.
4. A 422 `invalid_rows` or a soft cell warning with a row pointer marks that row
and shows the message beside it. Test: Go test on pointers; unit tests for
pointer parsing in useAutoSave and for the widget's row issue rendering.
5. Rows are writable through the data-entry PATCH. Test: Go test on
`withSchemaReadOnly` and an API write test.
6. Duplicate carries rows. Test: duplicatePrefill unit test.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-M4RSM7A (from TKT-0VGEGH3) covers the type; the widget
needs no new research.

**Existing Solutions:**
- A table library (AG Grid, TanStack Table) is rejected: rows are capped by `max` and flat, so a plain `<table>` with registry widgets is enough and keeps one widget code path.
- `widgets/registry.ts` `defaultRegistry.resolve` picks the cell widget, as `FieldRenderer.vue` does.
- `InlinePropertyValue.vue` swap treatment (draft, commit on leave) fits a whole-value edit.
- `useAutoSave.categorizeWarnings` already routes `/properties/<p>` warnings; extended for the row suffix.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Server: `metamodel.ValidationError` gains `Row`
(1-based, 0 = none) and `RowField`; `validateRowsValue` sets them. A method
`RowPointer()` returns the escaped `/<row-1>[/<field>]` suffix.
`entitymanager.partitionValidationErrors` and `dataentry.validationFieldErrors`
append it to the property pointer. `withSchemaReadOnly` stops marking rows
read-only. SPA: `WidgetProps` gains `rowIssues?: RowIssue[]` (`{row, field?,
message, severity}`). `utils/rowIssues.ts` parses a pointer into a property and
row issue. `useAutoSave` keeps `rowIssues` per property from 422 errors and
warnings, cleared when the property saves again. `SectionEditForm` →
`InlinePropertyValue` → widget forwards them; `DynamicForm` → `FieldRenderer`
does the same for create. `RowsWidget` in edit mode renders a table with one
registry widget per cell, row action buttons and an Add button; display mode
stays a table. Row issues show in both modes. Alternative rejected: parsing "Row
N:" from the message text; it is prose and may be translated.

**Files to modify:** internal/metamodel/{validation.go,rows.go,rows_test.go},
internal/entitymanager/validation.go,
internal/dataentry/{write_handler.go,affordances.go,*_test.go},
frontend/src/widgets/{RowsWidget.vue,types.ts,RowsWidget.test.ts},
frontend/src/utils/rowIssues.ts, frontend/src/composables/useAutoSave.ts,
frontend/src/components/forms/{SectionEditForm,InlinePropertyValue,FieldRenderer,DynamicForm}.vue,
frontend/src/components/entity/{duplicatePrefill.ts,DuplicateModal.vue}, i18n
locales, docs-project GUIDE-schema.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** The cell values come from the user. The server
validates every rows value (shape hard, cells soft) on the existing write path;
the client bound on `max` is only a convenience. Field-level ACL is unchanged:
the property is still gated by `visible:`/`editable:` verdicts, and only the
schema-wide read-only mark is lifted.

**Security-Sensitive Operations:** None new. The row pointer carries an index
and a declared field name (config, not a secret), never a value.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See acceptance criteria 1-6.

**Edge Cases:**
- Null or non-list value: edit starts from an empty list.
- A stored value past `max` (hand-edited): shown, Add disabled, Remove allowed.
- An empty row: kept as `{}`; required cells report a soft warning at its row.
- Field names with `/` or `~`: pointer escaped and unescaped.

**Negative Tests:**
- A write with more than `max` rows is refused with `invalid_rows` and a row-less pointer.
- A pointer with a non-numeric index is ignored by the parser.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Import cycle RowsWidget ↔ registry: the registry is read only at render time, so ES module order is safe; covered by the unit test.
- Enter in a cell commits the inline edit: accepted, matches other swap widgets.
Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] docs-project GUIDE-schema rows section: the form edits rows; error pointers.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-G0PBA20, RR-KV3KLMM, RR-Q07ZDRD (all addressed in
the approach).
