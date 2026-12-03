---
id: PLAN-C5KB1QA
type: planning-checklist
title: 'Planning: Halyard UI S3: kanban board lens'
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: enum boards (column_property) with swimlanes; lanes from columns
or the declared enum order with an Other lane; one grouped read with
field_verdicts; lane counts and a per-lane more link; card fields (property,
relation ids, relation count, comment count); cell_colors as shade tones; drop
rules from _actions, _fields and _transitions; moves as PATCH with version
tokens; quick add in a lane; open; live via the grouped delta subscription;
read-only with as_of. Out (follow-ups): columns_from and wall layout (need
grouping by relation on the server); column_summary sum/avg/min/max (need
per-group aggregates); manual order; add_column; header batch actions; busy and
lease badges; collapsed rails; static filters (stub page).

**Acceptance Criteria:**
1. A swimlane board passes vocab.CheckLens with counts from rela's group totals (TestKanban_Swimlanes).
2. Drops follow update rights and transitions; a required property never drops to Other (TestKanban_Swimlanes, TestKanban_Move).
3. A move PATCHes only changed properties with the client's tokens; a missing token or a 412 is stale (TestKanban_Move, TestKanban_MoveSwimlaneOnly).
4. Quick add POSTs title and lane values (TestKanban_Add).
5. Unsupported boards draw a stub; unknown ids and refused reads are not found (TestKanban_StubsAndErrors).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: design follows halyard-rela-design.md and the demo board)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** halyard-components go/demo/pages.go board and submit.go
move; S1 entity page (pages/stubs.go) for preconditions and outcomes; grouped
read internal/httpapi/listgrouped.go; row verdicts
internal/httpapi/rowfields.go.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** pages/kanban.go builds board@1 from one grouped read;
submit re-uses the build (S1 Submit) so drops and tokens come from a fresh read.
Alternative rejected: the SPA's read-everything-and-partition (unbounded reads
and client-side counts break the no-aggregate rule).

**Files to modify:** internal/halyardui/pages/kanban.go, kanban_test.go,
stubs.go (route), source/source.go (List, CreateEntity, ListPath), go.mod
(halyard-components/go).

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Page query: allowlist of q and filter keys
matching rela's pattern. Submit: lane id must be one of the build's lanes and in
the card's drops; values written come from the build's lane table; title trimmed
and required, validated by rela.

**Security-Sensitive Operations:** All reads and writes go through Host.API as
the bound user; rela re-checks ACL, transitions and preconditions on write.
Counts are rela's gated group totals.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] ~~Integration test approach defined (not just unit tests)~~ (N/A: halyardui imports only pkg; gating pinned by httpapi grouped-read tests)

**Test Scenarios:** see acceptance criteria.

**Edge Cases:** null and empty group keys; values outside columns; truncated
groups; per_group above the cap; q and as_of disable live; invalid filter keys
dropped.

**Negative Tests:** denied transition; no update right; required to Other;
missing token; 412; empty title; no create right; unknown board; refused read.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** S1 may change before merge: rebase. Boards with many cells get a
small per-lane size: laneCap keeps every lane covered. Effort: l.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: the Halyard UI is not released; docs come with S2 shell)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: internal UI module)

**Documentation Impact:** N/A

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-VWK65D7 RR-LN2OQ8V RR-GZMAZHH RR-QXBF3RS
RR-4KS1PVR RR-4193ZED RR-W67NM29 RR-D3OTYPT RR-CDZJEWX RR-QM0X2ET RR-2C08WC0
RR-KRO0N1F RR-5LNJSA4
