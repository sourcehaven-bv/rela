---
id: PLAN-BY91ZV2
type: planning-checklist
title: 'Planning: Records aggregate: totals by field'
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

In: `AggregateQuery.By`, `Point.Key`, `KeyText`/`CompareKeys`/`KeyPart`, the SQL
GROUP BY for counts by a field (`sqlrecords.FieldKey`, one expression per
database), the `by` parameter of the aggregate endpoint, conformance tests, the
records guide.

Out: pushing exact decimal sums into SQL (SQLite has no decimal type; folds keep
streaming, as before); a row bound on native folds.

**Acceptance Criteria:**
1. Points per value; no value is its own keyless point
(`TestAggregate_ByField`).
2. Native equals generic for by = none, string, integer, boolean, with
empty strings and absent values (`recordstest` aggregate conformance, run on
file, sqlite and postgres).
3. Undeclared or list `by` is `ErrInvalid` (`TestAggregate_ByField`).
4. Count by a field is a GROUP BY (`sqlrecords.groupCount`); the conformance
covers its result.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal store)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A.

**Existing Solutions:** `sqlrecords.Aggregate` already groups counts in SQL by
owner and bucket and streams field folds into `records.Folder`; records are
stored as plain JSON (`EncodeFields`), so both databases can read a field.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** the store takes a `FieldKey` at construction (nil
rejected): postgres `CASE WHEN jsonb_typeof(doc::jsonb -> ?) IN (...) THEN
doc::jsonb ->> ? END`, sqlite a `json_type` case that writes booleans as
`true`/`false`. The field name is a bound parameter. The Go fold keys with
`KeyText`, which writes the same text.

Alternatives rejected: streaming every row for a count by field (the design
review's finding); one SQL expression for both databases (`json_extract` writes
booleans as 1/0 on SQLite).

**Files to modify:** `internal/records/aggregate.go`,
`internal/records/service.go`, `internal/records/sqlrecords/*.go`,
`internal/records/pgrecords/pg.go`, `internal/records/sqliterecords/sqlite.go`,
`internal/records/recordstest/aggregate.go`, tests,
`internal/httpapi/records_handler.go`, `GUIDE-records`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** `by` must name a declared single-valued field of
the record type; the name reaches SQL only as a bound parameter (a quote in an
operator-chosen field name makes the SQLite path invalid and the query fails, it
cannot inject).

**Security-Sensitive Operations:**

| Threat | Mitigation |
| --- | --- |
| Totals over records the principal may not read. | Unchanged: the service checks the type's read permission and restricts owners to the readable ones before the store folds. |
| SQL injection through `by`. | The field name is a bound parameter in both expressions. |
| Cost. | A count by a field is one GROUP BY per chunk of 500 owners, as counts already are. A fold of a numeric field by a field streams the rows of the readable owners in range, as numeric folds already do (exact decimals). |
| Anonymous or many callers; instances; slow store. | Same as the existing aggregate endpoint: one query per owner chunk on the shared pool; no new endpoint. |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** each criterion names its test; the conformance runs the
native aggregate of sqlite and postgres against the generic fold.

**Edge Cases:** empty string vs absent; booleans; integers; rows with no
by-field.

**Negative Tests:** undeclared and list `by`.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** SQL and Go key text diverging; pinned by the conformance on both
databases. Effort: s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] `GUIDE-records`: the `by` parameter and `key`.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-IJQ6L82, RR-93GXFWS (addressed by the redesign)

Disclosure: a first version was written during the Halyard port; its design
review led to this redesign before the PR.
