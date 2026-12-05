---
id: PLAN-0IW01KR
type: planning-checklist
title: 'Planning: Search: counts per value of one property'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: `group_by` on `/_search` (`internal/httpapi/searchgroups.go`), the
store-counted path and the Go path, `ListMeta.GroupsPartial`, tests, the API
reference.

Out: record totals (separate ticket); grouping by more than one property;
group_by on a live `_search` subscription.

**Acceptance Criteria:**
1. Every hit counts, in list-card order
(`TestSearchGroups_CountsEveryHitInListCardOrder`,
`TestSearchGroups_FreeTextCountsInGo`).
2. A hidden value counts in no group, partial is set
(`TestSearchGroups_HiddenValuesCountInNoGroup`,
`TestSearchGroups_PolicyHidesOneValue` with a real `visible:` policy).
3. A structured count is one grouped read per type
(`TestQueryBudget_SearchGroupsIsOneGroupedRead`, scale-free in its `_SQLite`
twin).
4. A Go-path count over 20,000 hits is 422 (`TestSearchGroups_GoPathIsCapped`).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: extends an existing read)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal read path)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A.

**Existing Solutions:** `structuredPlan` / `searchPlan.searchQueries` already
turn a structured search into gated store queries per type (as the search page
uses); `store.GraphGroupHeaders` with `PerGroup=0` returns counts only; the list
card breakdown (`groupCounts`, `newAxisProperty`) defines the order and the
partial rule.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** for a planned structured query whose property is a
stored string-shaped one visible on every row of every type, run one counts-only
grouped read per type query and merge (declared order for one type, by count for
several). Otherwise run the search once more and count redacted hits in Go; free
text is capped by its relevance cap, other Go-path queries refuse above 20,000
hits.

Alternatives rejected: reusing the page's rows (the page reads only up to
offset+limit+1); always counting in Go (whole-type scan on postgres for every
dashboard load, the design review's finding).

**Files to modify:** `internal/httpapi/searchgroups.go`,
`internal/httpapi/entity_read_handler.go`, `internal/httpapi/api_v1.go`,
`pkg/apiwire/v1/responses.go`, tests, archguard API snapshot,
`docs/data-entry/api-reference.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** `group_by` names one property; the store path
requires a declared stored string-shaped property; a property no type declares
is a 400 `invalid_group`; any other counts by the property's value on redacted
rows.

**Security-Sensitive Operations:**

| Threat | Mitigation |
| --- | --- |
| A count discloses a hidden value. | The store path runs only when the property is visible on every row (`FieldVisibleOnEveryRow`); otherwise hits are redacted once and a hidden value counts in no group (AC 2). |
| A count includes hidden rows. | Store path: the per-type queries carry the read gate (`scopedQuery`); Go path: the search is row-gated. |
| Cost on large types. | Structured counts run in the store; free text is bounded by the relevance cap; other Go-path counts read at most 20,001 hits in bounded windows, whatever their `sort:` or types, and refuse above 20,000 (AC 4, `TestSearchGroups_GoPathCapHoldsForSortAndNoType`). |
| Anonymous or many callers; several instances; slow store. | Where `everyone` may read a type, anonymous callers can ask for counts; each is one grouped query per type on the shared pool, as a search page is; there is no rate limit on searches, as before. |
| Caching across principals. | Nothing is cached. |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** each criterion names its test; through the search handler
with a declarative ACL.

**Edge Cases:** several types (most hits first); more than 200 values in a type
(Go path); empty string values (null group).

**Negative Tests:** AC 4.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** low. Effort: s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] `docs/data-entry/api-reference.md`: counting hits by group.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-1LQGRVD (addressed by the redesign)

Disclosure: a first version was written during the Halyard port; the design
review of that version led to this redesign before the PR.
