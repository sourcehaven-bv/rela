---
id: PLAN-QUAVBFU
type: planning-checklist
title: 'Planning: Kanban relation-column moves send a relations precondition'
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: a kanban card move on a `columns_from` board (`moveCard` relation
branch in `KanbanView.vue`); omitting an empty `preconditions` object on
property moves (review nit RR-BPDUVC8). Out: wall grouping writes
(`useWallGrouping`: group onto, ungroup), which re-point the same edge from a
different gesture; a relations token on list rows.

**Acceptance Criteria:**
1. A move reads the card and sends the read's relations token as `preconditions.relations` (`KanbanView.columnsFrom.test.ts`, "re-points a dropped card with a full linkage").
2. A move whose stored edge differs from the one the board showed writes nothing and reports the conflict ("refuses a move when the stored edge changed since the board loaded").
3. A property move on a row without tokens sends no `preconditions` key.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small client change)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: in-repo contract)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: in-repo pattern)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `useGanttDrag.ts` reads the entity before a drag,
refuses when the stored value differs from the shown one, and sends the read's
tokens. This ticket applies the same pattern.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `moveRelationCard` GETs the card at its address,
compares the stored targets of the column relation with the row's, throws the
shared "changed elsewhere" message when they differ, and otherwise PATCHes the
full linkage with `preconditions.relations` from the GET.

Rejected: a relations token on list rows, because a row's edges are serialized
with a different neighbor filter than the set the PATCH checks, so the token
would not match.

**Files to modify:** `frontend/src/views/KanbanView.vue`,
`frontend/src/views/KanbanView.columnsFrom.test.ts`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** No new input. The server validates preconditions
(TKT-2VDVHF).

**Security-Sensitive Operations:** None new; the GET and PATCH go through the
shared API client and the server's ACL.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See the acceptance criteria. The server side of
`preconditions.relations` is covered by the TKT-2VDVHF tests.

**Edge Cases:** The GET returns no relations token (the PATCH is sent
unguarded); targets in another order (compared as sets).

**Negative Tests:** Stored edge differs: no PATCH.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** One extra GET per relation move. The relations token covers every
outgoing relation of the face, so a concurrent change to another relation
between the GET and the PATCH also gets a 412; the window is one round trip.
Accepted.

## Documentation Planning

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: no documented behavior changes; the conflict message already exists)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: no doc change)

**Documentation Impact:** N/A.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (Skipped: a small client change that copies the reviewed gantt pattern; the code review runs in the review phase)
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** None.
