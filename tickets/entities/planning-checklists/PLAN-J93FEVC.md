---
id: PLAN-J93FEVC
type: planning-checklist
title: 'Planning: Lists that show several entity types'
started: "2026-12-10"
completed: "2026-12-10"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

Design B was chosen on 2026-12-10: a list declares `entity_types: [a, b]`; an
abstract name expands to its variants.

**Scope:**

In scope (v1):
- Config: `entity_types:` on a list, exclusive with `entity_type`. Abstract names expand to variants at load. A duplicate type is a load error. One type after expansion behaves as a single-type list.
- Shared columns, `sort`, `filters` and `filter_controls` on properties every type declares with the same kind (and, for enums, the same declared values in the same order). Property columns, face column and title columns only. Roll-up properties are refused (changed in review: the merge cannot order rows on a value computed after the per-type reads).
- `condition:` compiled per type. `query_scope:` resolved per type: a named scope must exist on every type; absent means each type's own default.
- A list-keyed row endpoint `GET /api/v1/_lists/{id}/rows`, world-capable, behind the identity middleware. Parameter allowlist: `filter[...]` on shared properties, `sort`, `q`, `page`, `per_page`, `world`; any other parameter is 400. Rows carry their own `type` and serialize with their own plural; Link headers use the list path.
- Live updates for that route: its own live shape and query-key allowlist, in notify mode (changed in implementation: the list page subscribes in notify mode only).
- `GET /api/v1/{plural}?list_id=<multi-type list>` answers 400 naming the list route.
- Free-text `?q=` across the list's types: one `freeTextIDsForType` call per type, keeping today's per-type hit cap.
- Merge in httpapi: each type runs the existing list pipeline (pushdown or Go path) with `limit = offset + limit`; the parts merge with the Go sort comparator; the total is the sum of per-type gated counts. No store changes.
- SPA list page: per-row type label, cell widgets by row type, row links by row type, cache invalidation on change of any member type.
- Create: `create_forms: {type: form}` on a multi-type list. The button opens a type menu limited to types the principal may create.
- Sidebar navigation entry for the list (link only).

Out of scope (refused at load on a multi-type list, so nothing degrades
silently):
- `columns_by_type` (per-type columns), relation columns, busy columns, relation filter controls.
- `group_by`, `order: manual`, `assign`, `export_render`, `actions`, `toolbar_actions`, `suggestions`, `edit_form`, `detail_view` (rows use each type's default), `create_form`/`create_world` (use `create_forms`).
- References to a multi-type list from dashboard cards, nav `status:`, nav item children, page tabs, grids, commands (`page_type: list`) and `attach_render`.
- Export (the export button is hidden), prev/next step walk from the list (`/_position`).
- `configedit` support for `entity_types` (the key stays locked).
Each is a follow-up ticket if wanted.

**Acceptance Criteria:**
1. A list with `entity_types: [ticket, bug]` shows rows of both types, sorted by a shared property, paged, with a total equal to the number of visible rows, on fs, sqlite and postgres.
2. `entity_types: [isms.task]` (abstract) shows every variant.
3. Load errors with a specific message for: both `entity_type` and `entity_types`; an unknown type; a duplicate type; a roll-up in a column, sort, filters or filter controls; a column, sort, filter or filter control on a property missing on some type or with a different kind or enum order; any out-of-scope key; a reference to a multi-type list from an unsupported surface; a `query_scope` missing on some type; a `create_forms` key outside the list's types or a form for another type.
4. A principal who may not read `bug` sees only tickets, and the total counts only tickets. A row-level `when:` on one type gates only that type's rows.
5. A sort or filter on a property that is hidden on some rows of any member type is refused, as it is for a single-type list today.
6. `condition:` and `query_scope` apply per type.
7. `?q=` matches rows of every member type.
8. The create menu lists only the types the principal may create and opens that type's form.
9. Single-type lists are unchanged: golden wire fixtures and existing tests pass without edits.
10. A write to a row of any member type updates a live subscription on the list route.
11. Rows tie on the sort key break by id ascending; with no sort the order is id ascending, on every path.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the options were compared in the ticket body and the user chose B)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal query and config work)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: the codebase has the closer precedents below)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- Search across types: `readGate.SearchScope` builds `map[type]search.TypeScope` with a per-type ACL `GraphQuery` (`internal/httpapi/readgate.go:122`); pgstore ORs the per-type parts in one statement (`pgstore/visiblesearch.go:231,508`). It has no property predicates, property sort or count, so it is not reused directly; the per-type scope map is.
- Mixed-type sort already exists in Go: `applyV1Sorting` builds a def per row type (`internal/httpapi/api_v1.go:1068`).
- Mixed-type rendering: view sections `fields_by_type`/`columns_by_type` (TKT-HF0D5W).
- Abstract expansion: `metamodel.VariantsOf`, `dataentryconfig/abstracttypes.go`.
- Every list consumer was mapped; each one keys on one `typeName` (routes, pipeline stages, store queries, validation, SPA). See Approach.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

Delivered in two PRs.

PR 1, config and server:
- `dataentryconfig.List` embeds one new struct `ListTypes{EntityTypes []string; CreateForms map[string]string}`, so `List` grows by one exported field (plimsoll cap 25). `List.RowTypes()` returns the one type or the expanded set.
- Validation in `validateLists` loops the shared-property checks over every def. `validateMultiTypeList` refuses the out-of-scope keys. Reference validators (dashboard cards, nav status, nav children, page tabs, grids, commands, attach_render, assign) refuse a multi-type list by id.
- Conditions: `ListConditionID(listID, type)` compiles one program per type, like `ActionConditionID`.
- Read: a new `multiTypeListRead` in httpapi calls the existing `listPipeline` once per type with `offset = 0` and `limit = offset + limit`. Each call takes the pushdown path or the Go path for its own type, with its own field gate, narrowing, `lowerViewCondition` guards, face, world and withheld checks. The parts are merged with `filter.QuerySortApply` (tie on id ascending; id ascending when there is no sort) and sliced. The total is the sum of per-type `CountMatched` or Go-path counts. A type the principal cannot read contributes no rows and is skipped by the field gate.
- The face/world/withheld verdict switch shared by `scopedQuery` and `planListPushdown` is extracted into one helper, so no path rebuilds it.
- Route `GET /api/v1/_lists/{id}/rows` in a new `list_rows_handler.go`, registered behind the identity middleware and added to `worldCapablePath`. A single-type list delegates to the existing read.
- Live: a live shape for the route in `livepath_routes.go` with a query-key allowlist, notify mode.
- Collection `_actions.create` for a multi-type list: one entry per `create_forms` type that passes `computeCollectionActions` for that type.
- Wire: `v1.List` gains `entities []string` (omitempty); `entity` stays for single-type lists.

PR 2, SPA:
- `ListConfig.entities?: string[]`. `EntityList.vue` reads rows and subscribes live on `_lists/{id}/rows` when `entities` is set; per-row `getEntityType(row.type)` for cells; a type label column; `FilterBar` and `AdHocFilterMenu` get the first type's def (exact under the shared-property rule); the create button becomes a menu.
- `listRefresh.isListQueryOf` and `entityKeys` invalidate the list on any member type. Step walk, export button and batch actions are off for multi-type lists.

Alternatives rejected:
- A store `UnionQuery` (UNION ALL with an outer sort): loses the per-type index top-N on postgres, drops whole unions to the naive path on sqlite when one part is inexact, and needs a derived-table wrapper on both backends (RR-K3AVLVY, RR-4NFVQTN). The merge reads at most types × (offset + limit) rows, which is scale-free in store size.
- Reuse the search SQL: no property predicates, property sort, count or declared-value rank.
- `GraphQuery.EntityTypes []string` with one shared gate: the ACL gate is per type.
- Design C (union of lists): rejected by the user.

**Files to modify:**
- `internal/dataentryconfig/config.go`, `validate.go`, `validate_groupby.go`, `abstracttypes.go`, `dashboard_cards_validate.go`, `navitems.go`, `page.go`, `grid.go`, `assign.go`, new `multitype.go`
- `internal/conditionlint/viewcondition.go`, `internal/queryplan/queryplan.go`
- `internal/httpapi/list_pipeline.go`, `listpushdown.go`, `scopedread.go`, `queryservice.go`, `viewcondition.go`, `world.go`, `livepath.go`, `live_delta.go`, `router.go`, `schema_handler.go`, `views_handler.go`, new `list_rows_handler.go`, new `multitype_list.go`
- `pkg/apiwire/v1/responses.go`, `internal/openapi/*`
- `frontend/src/types/config.ts`, `components/lists/EntityList.vue`, `api/live.ts`, `utils/listParams.ts`, `utils/listRefresh.ts`, `api/*`, `FilterBar.vue`, `AdHocFilterMenu.vue`
- No store changes. No new unpaged reads.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- `data-entry.yaml` (operator): validated at load; every rule above is a load error, never a runtime fallback.
- Route `{id}`: looked up in `Cfg.Lists`; unknown → 404. List ids are config and not secret.
- Query params (`filter[...]`, `sort`, `q`, `page`): the existing parsers. The set of types comes only from config; there is no request parameter that names types, so a caller cannot widen a list.

**Security-Sensitive Operations (threat model):**
- T1 Row disclosure across types: each type runs the existing single-type pipeline, so `ReadQuery`, the face allowlist, the world and the withheld check apply per type through one shared helper. A type the principal cannot read contributes nothing. Tests: AC4; a face-scoped global grant on one type plus a world that excludes a row of each type, asserting rows and total.
- T2 Existence oracle through the total: the total is the sum of per-type gated counts (`CountMatched` or the Go-path count), never `GraphCount`. Test: AC4 asserts the total on every backend.
- T3 Field-value oracle through sort or filter: the field gate runs per type and refuses when any type hides the property on some rows. Test: AC5.
- T4 Redaction: rows go through the same per-entity visibility reader; redaction is per row and per type. Test: a field hidden on `bug` is absent on bug rows and present on ticket rows.
- T5 Create: the menu lists a type only when that type's create affordance passes; the write endpoint still authorizes. Test: AC8.
- T6 Cost: the number of parts is bounded by config; page size cap is unchanged; rows read are at most types × (offset + limit). Budget test pins calls and rows.
- T7 Value oracle through `condition:` pushdown: each type keeps `lowerViewCondition`'s guards (hidden attribute, type match), so a condition on a field hidden on some rows takes the Go path and is judged on the redacted row. Test: a condition on a property hidden on some bug rows admits none of them.
- T8 Free-text oracle: per-type search keeps `SearchScope` field scopes and the by-id re-gate. Test: a term only in a field hidden on bug rows returns no bug rows.
- T9 Identity: the route sits behind the identity middleware and fails closed without a `Request`. Test: no-identity request.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
- AC1, AC11: httpapi differential test: the merged result equals the all-Go result for all-lowered, mixed and none-lowered parts, ties, empty types and an offset past the end; run on fs, sqlite and postgres.
- AC2: config test with an abstract type and three variants; integration read.
- AC3: table-driven `ValidateConfig` tests, one case per error.
- AC4, AC5, T4: httpapi ACL tests with `acltest.Bind` principals.
- AC6: integration test with a per-type `condition:` and a per-type default scope.
- AC7: integration test with `?q=` matching one row of each type.
- AC8: handler test on `_actions` and an SPA unit test on the menu.
- AC9: existing golden wire corpus and frontend contract tests pass unchanged; new golden fixture for a multi-type list.
- AC10: live test: a write to each member type updates the subscription.
- Route: unknown parameter → 400; `list_id` on a `/{plural}` read of a multi-type list → 400.
- Budget: `storetest.Counting` test, 2 calls per type at 10 and 50 rows, rows read flat for 100 vs 1,000 entities.
- E2E: one Playwright test opening a multi-type list, sorting and following a bug row link.

**Edge Cases:**
- A type with zero rows; all types empty (empty message).
- Same id prefix across types; ties on the sort key (stable by type, id).
- A faced type in the set (world ranking per part).
- Enum property with the same values but a different order on two types → load error.
- Duplicate type in `entity_types` or a variant listed next to its abstract parent → load error.
- Abstract type that expands to one variant → single-type list.

**Negative Tests:**
- Unknown list id → 404. Sort on a non-shared property via the request → 400, as for an unknown property today.
- Every out-of-scope key → load error naming the key.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Pipeline refactor regresses single-type lists. Mitigation: single-type lists keep the existing path; golden wire corpus.
- Merged order differs from the Go path. Mitigation: differential test, tie on id only.
- Deep pages cost types × (offset + limit) rows. Mitigation: accepted for v1; type count is config-bounded; the budget test pins it.
- SPA assumes one type in many places. Mitigation: multi-type mode gates the features that are off, so each assumption is either handled or disabled.
- Scope creep into the refused surfaces. Mitigation: each is refused at load and becomes its own ticket.

Effort: xl (two PRs).

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- `docs-project/` data-entry list reference (`entity_types`, `create_forms`, the shared-property rule, refused keys); `docs/` is generated from it.
- OpenAPI for the new route.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Architecture and security reviews on 2026-12-10. All
addressed in this plan: RR-K3AVLVY, RR-4NFVQTN, RR-TJ10LYJ, RR-PYG6987,
RR-IZEB6DQ, RR-AZZHOL4, RR-8LHXDW7, RR-52HBBLE (significant); RR-7TF6C9O,
RR-PMWP7ZG, RR-O2COOZT, RR-VYGF920, RR-NP2AVCG, RR-QYLQ9B5 (minor); RR-ZODO4O2,
RR-D7ZLET6 (nit).
