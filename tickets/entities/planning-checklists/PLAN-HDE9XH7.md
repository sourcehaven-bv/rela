---
id: PLAN-HDE9XH7
type: planning-checklist
title: 'Planning: Live delta mode for grouped list reads'
started: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: `group_by` and `per_group` become accepted keys of a live list path, in notify and delta mode. A grouped body is `data` (rows in group order) plus `meta.groups` (key, total, first ids per group), so the existing delta machinery applies: rows by `_self`, `order` across groups, and the head (with `meta.groups`) whenever a total or a group's ids change.
Out: a separate per-group frame shape; group paging (an eq filter on one group is an ordinary list path already).

**Acceptance Criteria:**
1. `parseLivePath` accepts a list path with `group_by` and `per_group` and rebuilds them.
2. A delta subscription on a grouped path gets a reset with the rows and `meta.groups`; moving a row to another group sends a frame with the row and a head whose totals moved.
3. A write to a row the subscriber cannot read sends no frame, so group totals never count hidden rows.
4. `per_group=0` (counts only) works in delta mode: frames carry only the head.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: reuses delta mode and the grouped read)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: in-tree mechanism)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: in-tree pattern)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
`internal/httpapi/live_delta.go` (TKT-IA8DA1T) diffs any list envelope. `internal/httpapi/listgrouped.go` (TKT-DHT6IZS) answers grouped reads from gated rows; group keys are scalar, so a row is in one group and row keys stay unique.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
Add `group_by` and `per_group` to `liveListKeys`. No change to the diff: the head already carries `meta.groups`. Alternative rejected: a dedicated `groups` frame field. It duplicates the head and needs a second diff for no reader gain.

**Files to modify:**
`internal/httpapi/livepath.go`, `internal/httpapi/livepath_test.go`, `internal/httpapi/live_delta_test.go`, `docs/data-entry/api-reference.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
Threat model. Inputs: two more list keys from the stream owner; the list route validates them (`groupSpecFor`: declared scalar properties, at most `MaxGroupBy`, `per_group` 0..`MaxPerGroup`). An invalid value replays to the route's 400, as on GET.
Outputs: delta rows, order and the head with group keys, totals and ids, all from the subscriber's own gated replay.
Threats: (a) totals as an existence oracle: totals count only gated rows, and a group key must be visible on every row (`gateListQuery`, policy only), so a hidden write moves neither a total nor a key. Test. (b) `groups_truncated` is computed on the gated rows. (c) Cost: a grouped read serves at most 1000 rows (`groupedRowBudget`); the delta body cap (1 MiB) falls back to `live:changed`. The existing subscription caps apply.

**Security-Sensitive Operations:**
The replay as the subscriber, unchanged.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
AC1: `TestParseLivePath` rows. AC2 to AC4: `TestLiveDelta_Grouped*` over the real router with the ACL fixture of `TestLiveDelta_ACL`.

**Edge Cases:**
`per_group=0`; a row whose group key is unset (null key); a row moving out of the last row of a group (group disappears from the head).

**Negative Tests:**
Hidden writes send no frame.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
A busy board resends the head on every move; it is bounded by the group count and `per_group`. Effort: s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
`docs/data-entry/api-reference.md`, delta mode section: grouped paths.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** see review-responses linked to TKT-SKGS5QL.
