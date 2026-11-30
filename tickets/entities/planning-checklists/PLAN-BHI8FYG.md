---
id: PLAN-BHI8FYG
type: planning-checklist
title: 'Planning: Week grid for hour entry over records'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the record week grid from the spike (`grids:` config, `grid:`
navigation kind, `GridView.vue`), a batched read over several owners that is one
store query per page on every backend, ordered saves per cell, a conflict view,
docs and an e2e test. Out: bulk entity editing, time zones (days stay UTC
dates), live updates for records, creating or locking a week's owner, record
fields that reference an entity.

**Acceptance Criteria:**
1. `GET /_records/{type}/_batch` reads up to 100 owners with one store statement
per page: budget test on the SQL backend, owner-set case in `recordstest`.
2. A hidden owner reads the same as a missing one: service test.
3. Saves to one cell never overlap: a component test types, presses Enter and
blurs; one append reaches the API.
4. A 409 re-reads the cell and shows the other value; Enter saves over it with
the new revision, Escape takes the other value: component test.
5. `grids:` is documented in the data-entry guide.
6. An e2e test enters, edits, clears and pastes hours.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the spike on this branch was the research; findings are in the ticket)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: a plain table of inputs; no grid library needed)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: covered by the spike)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A (spike, TKT-GCDCD17 findings)

**Existing Solutions:**
- `records.AggregateQuery.Owners` and `sqlrecords.Aggregate` already bind an
owner set with `owner IN (...)`; the batched list follows that pattern.
- `sqliterecords.TestAggregateQueryBudget` is the budget-test pattern.
- The rows property type (TKT-0VGEGH3) stores rows inside an entity; this grid
edits records, a different store. No overlap with row keys, reference fields or
weighted roll-ups.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `records.ListQuery` gains `Owners []string`, an owner set the Service has
already filtered to readable owners. `sqlrecords` binds it as `owner IN`;
`filerecords` walks the set. `Service.ListOwners` pages until 5000 rows and sets
`truncated`. Renamed from the spike's `Rows`/`_rows` so it is not confused with
the rows property type.
- Frontend: the per-cell save queue moves to `utils/recordGrid.ts`. On a 409
the grid re-reads that owner's rows for the day and shows the other value.

Alternative rejected: a client-side loop over `/_records/{type}?owner=`; it is
one request per owner, the cost finding 4 of the spike names.

**Files to modify:** `internal/records/{records,rows}.go`,
`internal/records/{sqlrecords,filerecords,recordstest}`,
`internal/dataentry/records_handler.go`, `frontend/src/views/GridView.vue`,
`frontend/src/utils/recordGrid.ts`, `docs-project` data-entry guide,
`e2e/tests/record-grid.spec.ts` and a page object.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- `owner` query values: 1 to 100, else 400. Deduplicated. Filtered through
`Owners.Readable` before the store sees them.
- `from`/`to`: parsed by the existing `parseRange`; a bad value is 400.
- Record type: must exist and pass the type's read permission (`canRead`).
- `grids:` config: checked against the schema at load; it is operator config,
not a secret.

**Security-Sensitive Operations:** Threat model (STRIDE, against postgres):
- Information disclosure: a reader names owners it cannot see. Mitigation:
the row gate filters owners first; a hidden owner returns the same body as a
missing one (no existence oracle). `truncated` is computed after the filter, so
it reveals nothing about hidden rows.
- Elevation: writes from the grid use the existing append/update/delete
endpoints, which check the owner's update grant and the type's permissions. The
grid adds no write path.
- Tampering: a stale write is refused by the revision check (409); the grid
never retries silently. A cell in conflict saves only on an explicit Enter;
leaving it any other way saves nothing.
- Denial of service: at most 100 owners and 5000 rows per request, one
statement per 1000-row page.
- Spoofing/repudiation: unchanged; writes are audited by the records Service.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see the acceptance criteria; each names its test.

**Edge Cases:** repeated owner ids; an owner with no rows; the 5000-row cap
(truncated); a cell with two records (read-only); a decimal comma; a pasted
block larger than the grid (clipped).

**Negative Tests:** no owners or 101 owners (400); unknown type (404); bad range
(400); type without read permission (403).

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** UTC days can put a late-evening entry on the next day for users far
from UTC; documented, decision left open in FEAT-0K0CFPO. Effort: l.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** data-entry guide (`grids:` and `grid:` navigation).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-8VUQVOT (significant, addressed), RR-LKW6A32
(minor, addressed). Accepted: the owner check and the list are not atomic, as in
Aggregate; a pasted block writes its cells in parallel.
