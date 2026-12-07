---
id: PLAN-CP8POOK
type: planning-checklist
title: 'Planning: Grouped reads: per-group summaries and relation keys'
started: "2026-12-04"
completed: "2026-12-04"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: `summary` and relation keys on the grouped list read
(`internal/httpapi/listgrouped.go`), the wire types `ListGroup.Summaries` and
`GroupSummary`, `dataentryconfig.ParseSummaries` / `SummaryProblems`, the shared
redact-and-fold helper (`redactedWithRollups`), tests, the API reference.

Out: pushing sum, avg, min, max or a relation key into the store's grouped read
(TKT-5SXPBL1, the list Go path debt); `summary` as a live subscription key;
grouped search counts (separate ticket).

**Acceptance Criteria:**
1. Summaries fold every row of a group, not only the listed ones
(`TestListGroups_SummariesFoldEveryRowOfAGroup`).
2. A value hidden by `visible:` is left out and the summary says partial
(`TestListGroups_SummaryLeavesOutHiddenValues`,
`TestListGroups_SummaryFoldsOutValuesAPolicyHides` with a real `visible:`
grant that hides the value on one row of a group).
3. Invalid summaries are 400, including more than 8, a repeated summary, a
list property and text over 1 KiB, which is not echoed
(`TestListGroups_RefusesInvalidSummaries`, `TestListGroups_LongSummaryIsNotEchoed`);
a fold over more than 20,000 rows is 422
(`TestListGroups_FoldIsCappedAtMaxGroupFoldRows`).
4. A relation key groups by the served target, an unreadable target gives a
null key, many-valued and mixed keys are 400
(`TestListGroups_ByRelationGroupsByServedTarget`,
`TestListGroups_ByRelationHidesUnreadableTargets`,
`TestListGroups_RefusesManyValuedOrMixedRelationKeys`).
5. `summary=count` is one grouped read, scale-free on sqlite, and equals the
group totals (`TestQueryBudget_GroupedCountSummaryIsOneRead`, its `_SQLite`
twin, `TestListGroups_CountSummaryMatchesGroupTotals`).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: extends an existing read)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal read path)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal read path)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A.

**Existing Solutions:**
- Dashboard summary cards (`dashboard_summary.go`: `cardRows`, `foldSummary`)
already redact and fold sum, avg, min and max exactly; the grouped read reuses
`foldSummary` and the redaction through `redactedWithRollups`.
- `column_summary:` validation (`dataentryconfig.validateSummaries`) defines
the functions and property types; the query parameter reuses it.
- Relation filters (`relationFilterEdges`, `servedFilterNeighbors`) read a
page's edges in one query and the targets in one gated header batch; the
relation key reuses them.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `groupSpecFor` returns a `groupRequest` (store spec,
relation key, summaries). A request whose summaries are all `count` keeps the
store's grouped read and answers count from `HeaderGroup.Total`. Other summaries
and a relation key take the existing list Go path (gate, narrow, condition,
sort), then group the headers in Go: with a relation key the header carries only
the target id the principal reads. Summaries redact the group's rows once with
the roll-ups they read, then fold (AGENTS.md aggregate rule).

Alternatives rejected:
- SQL aggregates in the store's grouped read for sum, avg, min and max: exact
decimal sums with the dashboard's scale rules, date min/max and roll-up
properties do not map onto one SQL expression per backend, and a hidden value
must be folded out per row. Left to TKT-5SXPBL1 with the other Go-path shapes.
- Computing summaries in the UI: wrong once a group has more rows than
`per_group`, and it repeats the redaction rules in every client.

**Files to modify:** `internal/httpapi/listgrouped.go`,
`internal/httpapi/entity_read_handler.go`, `internal/httpapi/dashboard_card.go`,
`internal/httpapi/dashboard_summary.go`, `internal/dataentryconfig/summary.go`,
`pkg/apiwire/v1/responses.go`, the archguard API snapshot and unpaged-read
allowlist reason, tests, `docs/data-entry/api-reference.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** `summary` is parsed as `function[:property]` and
validated against the type's declared properties and the `column_summary:`
allowlist of functions and types; anything else is 400. A relation key must be a
declared relation that starts at the type with `max_outgoing: 1` and be the only
key.

**Security-Sensitive Operations:**

| Threat | Mitigation |
| --- | --- |
| A summary discloses a hidden value. | Rows are redacted once, then folded; a hidden value is left out and marks the summary partial. Pinned by AC 2. |
| A summary or group counts a hidden row. | The rows come from the gated list pipeline; a hidden row is not in the set. |
| A relation key discloses a target the principal may not read. | Targets go through the gated header batch (`servedIDsStrict`); an unread target gives a null key, so the row's group says nothing about it; a gate error is a load error, never a null key. Pinned by AC 4. |
| A summary is cached across principals. | Nothing is cached; each read folds for its principal. |
| A request scans a large type. | `count` stays on the pushed-down grouped read. Other summaries and a relation key read the list's headers on the Go path (existing debt, TKT-5SXPBL1), then fold at most `maxGroupFoldRows` (20,000) rows: above it the read is a 422 `group_too_large` before any redaction or fold. The answer is bounded by 200 groups and 8 summaries per group. `summary` is not a live subscription key; a relation key on a live grouped list costs what other Go-path list subscriptions cost today. |
| Anonymous or many callers force the scan. | Where the operator grants `everyone` read on a type, an anonymous caller can ask for these reads; there is no rate limit on list reads. Each read scans the type's headers once (the scan is not capped, as on every Go-path list read) and folds at most 20,000 rows. With several instances on one postgres, each read is one header query on the shared pool, the same as an unpushed list page; a slow store slows these reads as it slows every list read. Accepted residual risk, removed by TKT-5SXPBL1 pushing these shapes into the store. |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** each criterion names its test; the tests go through the
list handler with a declarative ACL. The `visible:` fold is pinned with a real
policy; that a row the principal cannot read never counts is the list
pipeline's row gate, pinned by its own tests, since summaries fold only rows
that gate returns. `TestQueryBudget_GroupedGoPathCallsAreConstant` pins that
the Go-path shapes make the same store calls at 10 and 50 rows.

**Edge Cases:**
- A group whose rows have no value: the summary has no value.
- `per_group=0` with summaries: counts and summaries only.
- A row linked to two targets over a `max_outgoing: 1` relation (bad data):
the lowest served id, so the answer is stable.

**Negative Tests:** AC 3 and the relation-key refusals of AC 4.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** cost of non-count summaries on large types (documented debt). Effort:
m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] `docs/data-entry/api-reference.md`: grouped list reads, summaries and
relation keys.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-KXN0MJ8, RR-IESSL2D, RR-IVA11ZU (from the design
review of the API additions; all addressed)

Disclosure: the code was written during the Halyard port before this ticket; the
design review ran on that code and this plan addresses it.
