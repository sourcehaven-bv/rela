---
id: PLAN-L3MD4N5
type: planning-checklist
title: 'Planning: Form sends rows edits as row ops'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the data-entry autosave (`useAutoSave`) sends a rows property's
edits as row ops; `RowsWidget` gives rows it adds a client key; the shape check
accepts the reserved `key` cell; a 422 `invalid_row_op` re-reads and reports.
Out: Lua, MCP, CLI and sync (sibling sessions); server changes; a `move` op (the
API has none); merging a refused row edit onto the fresh value.

**Acceptance Criteria:**
1. A rows edit sends `rows: {p: [ops]}` and no `properties.p` when every base row has a key. Unit test on the PATCH body.
2. Two pages editing different rows of one task both keep their change. E2E.
3. A 422 `invalid_row_op` re-reads the entity, shows the current rows and a message on the field. Unit test.
4. Rows with a `key` cell render and edit, and the key survives edits. Unit test on `rowsShapeProblem` and `RowsWidget`.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: approach follows the existing API)
- [x] ~~Searched for existing libraries~~ (N/A: a keyed list diff is a few lines)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: small client diff)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `internal/entitymanager/rowops.go`: the server ops (insert/update/remove, `before`, client keys allowed).
- `frontend/src/composables/useAutoSave.ts`: per-field merge bases (`propBase`), preconditions, 412 retry.
- `frontend/src/composables/autoSaveMerge.ts`: pure merge helpers; the diff goes next to it as a pure module.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- New pure `rowOps.ts`: `diffRows(base, local)` returns ops or null. Null (send the whole list) when a base row or an existing local row has no valid key, or keys repeat. Removes first, then updates (changed cells; a cleared cell is `null`), then inserts in reverse order of the local list, each `before` the next local row. Kept rows out of order (not in the longest increasing run of base positions) are removed and inserted again with all their cells.
- `useAutoSave.runPatch`: for each property in the batch whose schema type is `rows` (schema store lookup), diff `propBase[k].value` against the local value. Ops go to `patch.rows[k]`; the property leaves `patch.properties` and gets no precondition, so a rows-only patch is unpinned on the server. An empty op list drops the property.
- Base after a save: when the form takes the server value, the base is that value (as today). When the field is held (user kept editing), the base is the local list that was sent, not the server value; otherwise the next diff would remove other users' rows that the form does not show.
- 422 with problem type `invalid_row_op`: refetch the entity, apply each rows property of the batch to the form, move its base to the fresh value, and show `form.autosave.rowsChanged` on the field. Other properties in the batch get the usual error.
- `RowsWidget.addRow` adds `{key: <random>}`; the widget keeps the `key` cell through `setCell`; `rowsShapeProblem` accepts a `key` cell that is a string.

**Alternatives rejected:** a per-caller `rowsProperties` option (three callers
to wire; the schema store already knows); merging a refused op onto the fresh
value (guesswork about user intent).

**Files to modify:** `frontend/src/composables/rowOps.ts` (new) + test,
`useAutoSave.ts` + test, `widgets/RowsWidget.vue`, `widgets/rowIssues.ts` +
tests, `api/entities.ts` (`EntityPatch.rows`), `i18n/locales/{en,nl}.json`,
`e2e/tests/fixtures.ts`, `e2e/pages/form.page.ts`, new
`e2e/tests/rows-concurrent.spec.ts`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Row values come from the user's form and the
server's read. The server validates every op (key allowlist, cell declarations,
max) and applies the same ACL and field gates as a property write. Client keys
use `crypto.getRandomValues` over the key alphabet.

**Security-Sensitive Operations:** None new. Unpinned row ops are the server's
documented contract (TKT-U0M2FS1). The refetch on 422 uses the same gated GET as
the 412 path.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** AC1 `useAutoSave.test.ts` body assertions; AC2
`e2e/tests/rows-concurrent.spec.ts`; AC3 `useAutoSave.test.ts` with a mocked
422; AC4 `rowIssues.test.ts`, `RowsWidget.test.ts`.

**Edge Cases:** empty base or local (null/undefined/`{}`); keyless base rows
(whole list); duplicate keys (whole list); reorder; a held field after a save
keeps the sent base; no change gives no request.

**Negative Tests:** 422 `invalid_row_op` path; a 422 of another type keeps the
existing error path.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A diff bug could drop rows. Mitigation: a property test in
`rowOps.test.ts` applies the ops with a TS copy of the server semantics and
checks the result equals the local list. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** a note in the data-entry docs (docs-project) that
concurrent edits to different rows both keep.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-CATPKU8 (significant, addressed in diff design),
RR-70C2BD8, RR-2C26P6C, RR-WP6UFLM
