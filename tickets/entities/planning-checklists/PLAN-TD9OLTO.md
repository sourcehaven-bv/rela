---
id: PLAN-TD9OLTO
type: planning-checklist
title: 'Planning: Live wakes for records, comments, piles and git'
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

In: `internal/wakeup` (topic hub), success-only wakes in the records, comments
and piles services, the git sync wake, topic rounds in the live hub
(`live_wakes.go`), the four route groups as live paths, safety turns for woken
routes, tests, the API reference.

Out: NOTIFY between nodes (the safety turns bound cross-node staleness); command
jobs (separate ticket).

**Acceptance Criteria:**
1. Writes frame only what they move (`TestLiveRoutes_CommentWriteFramesReadersOnly`,
`TestLiveRoutes_PileWriteFramesItsOwnerOnly`,
`TestLiveRoutes_RecordWriteWakesItsTypeOnly`).
2. A refused write wakes nothing (the refused comment in
`TestLiveRoutes_CommentWriteFramesReadersOnly` leaves no pending wake).
3. Woken routes take safety turns (`TestLiveRoutes_WokenRoutesTakeSafetyTurns`).
4. Routes parse with their keys (`TestParseLivePath`).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: follows the channel topic design)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A.

**Existing Solutions:** channel topic rounds (`live_topics.go`, TKT-ZU7P13): a
topic learned from the subscription's own replay, a topic round on the tick, a
full round still covering everything; the safety turns that bring busy lists and
the inbox up to date across processes.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** see the ticket. Services wake in a deferred check of
their named error result, so only a successful write wakes. The hub forwards
each service subscription's topics into a pending set; the tick takes it and
adds it to the topic round's filter.

Alternatives rejected: NOTIFY of topics between nodes (payloads are visible to
every schema on the database, so topics would need hashing, and the safety turns
already bound the delay); a full round per wake (the design review's finding).

**Files to modify:** `internal/wakeup/*`,
`internal/records/{service,mutate}.go`, `internal/comments/service.go`,
`internal/piles/service.go`,
`internal/httpapi/{live,live_topics,live_wakes,live_inbox,livepath,livepath_routes,watcher,handlers_git,piles_handler}.go`,
`.go-arch-lint.yml`, tests, `docs/data-entry/api-reference.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** subscription paths are checked against the route
table; a topic never comes from the client (from the path's checked segments, or
recorded by the server's own replay).

**Security-Sensitive Operations:**

| Threat | Mitigation |
| --- | --- |
| A frame discloses a comment or pile the subscriber may not read. | A topic round only selects subscriptions; each replays as its subscriber through the same ACL and frames only when that answer moved (AC 1: bob, who cannot read the ticket, gets no frame). |
| A frame's timing discloses a write. | A write wakes the topic of what it changed; a subscriber is replayed and framed only when its own answer moved. A pile topic is the owner's, learned from that owner's replay. |
| Refused writes force rounds (amplification). | Only successful writes wake (AC 2). |
| Many subscriptions per write. | A topic round replays only subscriptions with that topic, deduped per identity, under the round cap and budget; an ownerless records aggregate counts against the diagram caps. |
| Several instances. | Hubs are in-process; woken routes take safety turns, so another node's write arrives within about 14 s (AC 3). |
| Anonymous subscribers. | In open mode all anonymous callers are one identity: a topic round and a safety turn replay one (identity, URL) pair once for all of them (the hub dedupes replays per fingerprint), each stream holds at most 16 subscriptions, heavy routes share one diagram cap of 4 (`TestLiveGantt_AnonymousShareTheGanttCap` pins the shared cap), and heavy routes take no safety turns. Rounds stay under the round cap and budget. Modes with sign-in refuse anonymous callers at the edge. |
| Slow store. | Topic rounds share the round budget; late replays become refetch frames, as other rounds. |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** each criterion names its test; comment and pile tests run
through the real router with the real services.

**Edge Cases:** comment on another entity (no frame); entity rename/delete (pile
any-owner topic); expiry wakes every record type.

**Negative Tests:** AC 2; refused paths in `TestParseLivePath`.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** a write path that forgets to wake; mitigated by waking in the
service, not in handlers. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] `docs/data-entry/api-reference.md`: live paths for records, comments,
piles and git.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-XMLOWTW, RR-EMXOK7S, RR-WSWLT2C (addressed by the
redesign)

Disclosure: a first version was written during the Halyard port; its design
review led to this redesign before the PR.
