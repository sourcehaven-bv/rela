---
id: PLAN-IY6FSHT
type: planning-checklist
title: 'Planning: Range predicates on date properties in pushdown and derived indexes'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: list `filter[p][gt|gte|lt|lte]` on a scalar default-format `date`
with a calendar-day bound is pushed to the store as `OrderDate`; the Go filter
path reads such a stored date as the store does. Out: range filters as list
index columns and index use under generic plans (TKT-YQO6XOC); per-control
indexes (TKT-2N9T4TQ); datetime, time-of-day and custom-format ranges stay on
the Go path.

**Acceptance Criteria:**
1. An eligible range is pushed; other shapes decline. Test:
TestListPushdown_Eligibility.
2. Pushed and Go pages agree, page for page, on canonical data and on every
odd stored shape. Test: TestListPushdown_MatchesGoPathPageForPage,
TestListPushdown_DateRangeMatchesGoPath.
3. A range on the sort key is an index condition on the list index. Test:
TestGraphQueryExplainDateRangeUsesDerivedListIndex (postgres).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: extends an existing pushdown)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: store primitives exist)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: in-repo pattern)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `store.OrderDate` and `queryplan/datelower.go`
(TKT-4Z2BIRG) for conditions; `graphquerynaive.calendarDate`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `dateRangePredicate` in `planListPushdown`;
`store.CalendarDay` exported and used by naive and by `applyV1Filters` via
`gatedListQuery.def`. Rejected: a trailing range column in `listIndexSpec` now,
since the bound property name defeats it under generic plans (RR-SZWTGLB).

**Files to modify:** internal/httpapi/{listpushdown.go,api_v1.go,
listfieldgate.go,gantt_userquery.go}, internal/store/graphquery.go,
internal/store/graphquerynaive/naive.go, GUIDE-data-entry.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Query string; a bound must pass
`store.IsCalendarDate`, else the Go path handles it as before. The value is a
bind parameter.

**Security-Sensitive Operations:** The predicate joins the principal's gated
list query; field gating of filter properties is unchanged.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see acceptance criteria.

**Edge Cases:** time.Time values, timestamp strings, impossible day, TBD, empty,
number, bool, list, null, ties at the bound.

**Negative Tests:** datetime, custom format, list, integer, string, time-of-day
bound, impossible-day bound, repeated key decline.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Go-path change for unmigrated timestamp strings in date properties;
documented in the guide and the ticket. Effort s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] docs/data-entry.md (URL filter rules)

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-PI5MA36, RR-87FPRUT, RR-GOLZMVL, RR-SZWTGLB,
RR-U6BIO19, RR-KZP88Y0, RR-HGR7EMC, RR-Y180TQH
