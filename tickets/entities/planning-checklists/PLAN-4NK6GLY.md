---
id: PLAN-4NK6GLY
type: planning-checklist
title: 'Planning: Live paths for read routes'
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

In: `livepath_routes.go` (route shapes and their query keys), the route branch
of `parseLivePath`, the heavy flag in `liveTargets`, the replay chain serving
`uiRoutes` under a UI, tests, the API reference.

Out: records, comments, piles, git status (need wakes outside the graph:
separate ticket); command jobs (separate ticket); topic-scoped rounds.

**Acceptance Criteria:**
1. Routes parse with their keys, others refused (`TestParseLivePath`).
2. A hidden match does not frame (`TestLiveRoutes_SearchGatesHiddenMatches`).
3. Heavy shapes share the diagram caps (`TestLiveRoutes_HeavyShapesShareTheDiagramCaps`).
4. UI routes replay under a UI only (`TestLiveRoutes_ReplayServesUIRoutesUnderAUI`).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: extends the live path table)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A.

**Existing Solutions:** the live hub's shapes (`liveShapeOf`), its
per-fingerprint replay through `liveReplayChain`, and the gantt caps
(`liveMaxGanttPerConn`, `liveMaxGanttPerIdentity`) for replays that read a whole
type.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** a table of route shapes with allowed query keys,
repeatable keys and a heavy rule; replay path rebuilt from checked segments.
Heavy shapes count as gantts in `liveTargets` and `liveHub.replace`.

Alternatives rejected: refusing heavy routes on live paths (a dashboard must
stay live in the UI); a separate cap per shape (one diagram budget is simpler to
reason about and to document).

**Files to modify:** `internal/httpapi/livepath.go`,
`internal/httpapi/livepath_routes.go`, `internal/httpapi/live.go`,
`internal/httpapi/router.go`, tests, `docs/data-entry/api-reference.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** the subscription path is checked against the
route table: known segments, safe path segments, allowed query keys, no repeats
except where the GET repeats them; anything else is 400.

**Security-Sensitive Operations:**

| Threat | Mitigation |
| --- | --- |
| A frame shows data the subscriber may not read. | Replays run as the subscriber through the same handlers and ACL middleware; a frame is sent only when that principal's answer moved (AC 2). |
| A timing side channel: a frame after a write the subscriber cannot see. | The routes answer only from what the subscriber reads: nav status and items count and page gated lists, `_me` is the caller, flows list through the flow service as the caller, search runs in the read scope, dashboards, cards and sankeys fold gated rows, documents render through the gated readers (a `command:` render is cached by the hash of the entities the reader can see). A hidden write therefore does not change the answer and sends no frame (`TestLiveRoutes_HiddenWriteFramesNoRoute`, `TestLiveRoutes_SearchGatesHiddenMatches`). |
| A subscription reaches a write, a download or the event stream. | Only GET routes in the table; documents refuse `refresh` and the export; the replay mux has no event stream or webhook. |
| Replays exhaust the server. | Heavy shapes (sidebar badges, dashboards, cards, sankeys, documents, grouped search) share the diagram caps (2 per stream, 4 per identity, all anonymous callers as one; `TestLiveRoutes_HeavyShapesCountAcrossStreams`); replays are deduped per identity and bounded by the round cap and budget. A script document runs its Lua for each subscriber on each round, inside the same caps and budget. |
| Several instances, slow store. | Each node replays its own subscribers on its own rounds; a slow store slows rounds, and the round cap and budget turn late replays into a refetch frame (existing behaviour, `TestLiveHub_RoundCapFallsBack`). |
| Anonymous callers share one cap. | In open mode all anonymous callers are one identity, so four heavy subscriptions are the limit for all of them together: one client can hold them and the next is refused with 429 `too_many_gantts` (accepted residual risk, as for gantts; DEC-QN21QLD). Non-heavy route subscriptions are bounded at 16 per stream; the 64-per-identity total does not apply to anonymous callers, as on every live path. |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** each criterion names its test; replays go through the real
router with a declarative ACL.

**Edge Cases:** unknown query keys, repeated keys, document export and refresh,
records/comments/piles/git/jobs paths (refused here).

**Negative Tests:** the refused cases of `TestParseLivePath`.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** round cost from many route subscriptions, bounded by the caps and the
round budget. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] `docs/data-entry/api-reference.md`: live subscription paths.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-AHGT38T, RR-RRG282I (addressed)

Disclosure: a first version was written during the Halyard port; its design
review led to this narrower redesign (records, comments, piles, git and jobs
split off) before the PR.
