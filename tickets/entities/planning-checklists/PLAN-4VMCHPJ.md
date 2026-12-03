---
id: PLAN-4VMCHPJ
type: planning-checklist
title: 'Planning: Grouped list read: count and first N rows per group in one store query'
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: an optional store capability that returns, per group of one or
more scalar properties, the group's matched count and its first N rows; native
SQL on pgstore and sqlitestore; a generic fallback (memstore, fsstore,
decorators); `group_by` and `per_group` on `GET /api/v1/{plural}`, on both the
pushdown and the Go list path. Out: computed `group_by` (condition groups),
grouping by list or relation values, paging inside a group (that is the ordinary
list call with an `eq` filter), SPA changes, MCP.

**Acceptance Criteria:**
1. `GET /api/v1/tickets?group_by=status&per_group=2` returns `meta.groups` with key, total and ids per status, ordered by the enum's declared order; `data` holds the rows of every group. Test: httpapi handler test.
2. Two keys (`group_by=status,priority`) give one group per present (status, priority) pair. Test: handler and store tests.
3. A row hidden by the ACL is not in any group total. Test: handler test with a gated principal.
4. A `group_by` property hidden from the principal on some row is refused with 400 property_not_visible. Test: handler test.
5. Every backend returns the same groups as the naive reference. Test: storetest conformance + differential on memstore, fsstore, sqlite, postgres.
6. The pushdown path costs one store call regardless of row count and group count. Test: storetest.Counting budget test at 10 and 50 rows, and AssertScaleFree.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-YX09WX4 (sdui spike, finding 1)

**Existing Solutions:**
- `store.PositionQueryer` / `store.GraphPosition` (internal/store/position.go): optional capability plus generic fallback. Same pattern.
- `listpushdown.go` planListPushdown: the gated, pushed GraphQuery the grouped read reuses.
- `GraphQuery.OrderBy` / `OrderSpec.Values`: group order uses the same semantics, so a workflow enum groups in workflow order.
- Window functions (`row_number`, `count(*) OVER`, `dense_rank`) are the standard top-N-per-group SQL; both PostgreSQL and SQLite (>= 3.25) support them. No library needed.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `store.GroupSpec{By []OrderSpec, PerGroup, MaxGroups}` and `store.HeaderGroup{Key []GroupValue, Total, Rows []EntityHeader}`, `GroupValue{Value string, Present bool}`. Result `GroupPage{Groups, Truncated}`.
- Optional `store.GroupPager.GraphGroupHeaders(ctx, q, spec)`; `store.GraphGroupHeaders(ctx, gq, q, spec)` uses it or falls back to one GraphQueryHeaders read ordered by By then q.OrderBy and splits it in Go (`store.GroupSorted`).
- InWorld queries only; q.Limit/Offset must be zero. PerGroup 0..MaxPerGroup (0 = counts only); MaxGroups 1..MaxGroupCount. Truncated reports more groups than MaxGroups.
- pgstore/sqlitestore: the existing graph source, wrapped as `SELECT cols, g_total, g_rank FROM (SELECT e.*, row_number() OVER (PARTITION BY keys ORDER BY q.OrderBy, id) g_rn, count(*) OVER (PARTITION BY keys) g_total, dense_rank() OVER (ORDER BY group order) g_rank FROM source) e WHERE g_rn <= max(PerGroup,1) AND g_rank <= MaxGroups+1 ORDER BY g_rank, g_rn`. A row past PerGroup only carries the count. sqlite keeps its naive fallback for unsafe names and inexact sort keys.
- httpapi: `group_by` (1 to 3 comma-separated properties, string-shaped, gated by gateListQuery as use "group by") and `per_group` (default 25, max 100). `listPipeline.listGroups` uses pushdownPlan when eligible and calls store.GraphGroupHeaders; otherwise groups the Go path's filtered, sorted set with store.GroupSorted. Response: `meta.groups: [{key: {prop: value|null}, total, ids}]`, `meta.groups_truncated`, `data` = served rows in group order; `meta.total` = sum of totals.

Alternatives rejected: server fan-out per cell (2 store calls per cell, grows
with board size); counts only (client still calls per cell).

**Files to modify:** internal/store/{graphgroup.go,graphquery.go},
internal/store/graphquerynaive/naive.go, internal/store/pgstore/graphgroup.go,
internal/store/sqlitestore/graphgroup.go, internal/store/storetest (conformance,
differential, counting),
internal/httpapi/{list_pipeline.go,listpushdown.go,listfieldgate.go,entity_read_handler.go,api_v1.go},
pkg/apiwire/v1/responses.go, docs-project data-entry API guide, frontend types
if generated.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- `group_by`: request query. Each name must be a declared, string-shaped property of the type (allowlist from the metamodel); otherwise 400. At most 3 names, no duplicates.
- `per_group`: integer 0..100; otherwise 400.
- Property names reach SQL only as bind parameters (pg) or through sqlite's jsonPath guard, which falls back to naive when unsafe. Declared enum values are literals escaped as OrderBy already does.

**Security-Sensitive Operations (threat model):**
- T1 Count as existence oracle: a group total that counts hidden rows reveals entities. Mitigation: the grouped query IS the principal's compiled read query (same as listpushdown), so rows are gated before they are counted; the Go path groups the already gated set. Test AC3.
- T2 Value disclosure through placement: grouping by a field redacted on some rows would reveal the hidden value by the group a card sits in. Mitigation: gateListQuery refuses a group_by property not visible on every row (400, like sort). Test AC4.
- T3 Group key from a hidden row: keys come only from served rows, and a group with no visible row does not exist (no declared-but-empty groups are synthesised from data). Empty enum columns are the client's to draw from the schema.
- T4 Resource exhaustion: MaxGroups (200) and PerGroup (100) bound each factor, and groupedRowBudget caps their product at 1,000 rows; the scan cost equals today's count query. Group count above the cap sets `groups_truncated`.
- T5 Faced types and worlds: InWorld only, the same world scope and FaceIn as the list path.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** AC1/2: httpapi tests on memstore. AC3/4: handler tests with
gated principal and visible: rule. AC5: storetest.RunGroupPageTests in the
conformance suites of all four backends plus the random differential. AC6:
Counting budget + AssertScaleFree.

**Edge Cases:** Absent and JSON-null values form one "absent" group, sorted last
ascending; empty string is its own group; undeclared enum value after declared
ones; PerGroup 0 (counts only); groups beyond MaxGroups; empty result;
descending group order.

**Negative Tests:** group_by on unknown, list, integer or rows property → 400;
more than 3 keys; per_group -1 or 101 → 400; store refuses Limit/Offset set,
non-InWorld faces, PerGroup/MaxGroups out of range with ErrInvalidQuery.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** SQL and Go disagreeing on group boundaries for non-string values:
mitigated by the string-shaped allowlist and sqlite's existing inexact-key
probe, and pinned by the differential test. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] docs/data-entry.md (via docs-project GUIDE-data-entry): list API `group_by`/`per_group`.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-N8F3A7Z (group_by through the field gate),
RR-NZ7ZLAP (page>1 and per_page refused with group_by), RR-G0I4QY0 (roll-up
group keys refused), RR-R5BKGBD (sqlite probe covers group keys). All addressed
in the approach.
