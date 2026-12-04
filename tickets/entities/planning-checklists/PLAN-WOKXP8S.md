---
id: PLAN-WOKXP8S
type: planning-checklist
title: 'Planning: uihost: Watch accepts the callers _events accepts'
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

In: the anonymous check in `liveWatch.watch` (`errWatchNoPrincipal` becomes
`errWatchNoStash`), a bound on watch-round loopback reads, the `Host.Watch`
godoc, the DEC-QN21QLD amendment, tests.

Out: any change to the `/api/` edge or to `_events`; the stream caps; the
Halyard UI (FEAT-DRUYKUW S1 and later).

**Acceptance Criteria:**
1. Open mode, anonymous caller: `Watch` runs the first round and a round with
the changed key after a write (`TestWatch_AnonymousInOpenModeIsLive`).
2. JWT mode, and any mode with a declarative ACL: an anonymous request to a
UI API route and to `_events` is refused with 401 at the edge
(`TestWatch_AnonymousRefusedWhereEventsRefuses`, one case per mode). Header mode
without an ACL accepts anonymous callers on both, as today.
3. A context without the edge mark or without a stashed principal is refused
with `ErrWatchRefused` (`TestWatch_Refusals`).
4. DEC-QN21QLD states the rule and its caps.
5. The loopback reads of watch rounds in flight across every watch are
bounded, and a watch that ends while its read waits returns
(`TestWatch_ConcurrentRoundReadsAreBounded`); the anonymous identity skips the
total cap (`TestWatch_AnonymousSkipsIdentityCap`).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: one-condition change)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal gate)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal gate)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A for this change.

**Existing Solutions:**
- `/api/v1/_events` (`internal/httpapi/watcher.go`) accepts any caller the
`/api/` edge lets through and registers a live connection for it.
- `liveHub.replace` (`internal/httpapi/live.go`) already treats the anonymous
identity as shared: the total cap is skipped, the gantt cap bounds all anonymous
callers together.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Drop the `owner.User == principal.Unknown || owner.User
== ""` refusal in `liveWatch.watch`; keep the refusal when no principal is
stashed (`errWatchNoStash`). The edge decides who may call; `Watch` follows
`_events`. A shared semaphore (`liveHub.watchRounds`, cap `liveWatchParallel` =
4) rides on each round's context (`watchSlotsKey`); `uiLoopback.RoundTrip`
holds a slot per read, so the UI's own work in a round, such as writing to
its client, holds none.

Alternatives rejected:
- A local fallback principal for open mode: it would give anonymous UI
streams an identity `_events` does not have, so the two live paths would differ
in caps and attribution.
- Keep the refusal and let UIs poll: the Halyard UI would not be live in
rela's default mode, which is the mode most users run.

**Files to modify:** `internal/httpapi/live.go`, `internal/httpapi/live_watch.go`,
`internal/httpapi/live_watch_test.go`, `internal/httpapi/uiloopback.go`,
`pkg/uihost/uihost.go`, `tickets/entities/decisions/DEC-QN21QLD.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Subscriptions come from the UI and are checked
by `liveTargets`, the same validation as a subscription PUT (key pattern, path
shapes, 16 per stream). Unchanged.

**Security-Sensitive Operations:**

| Threat | Mitigation |
| --- | --- |
| An anonymous caller reads data it may not read. | Each round replays GETs through `uiLoopback` with identity resolved afresh; the anonymous caller gets what an anonymous `/api/v1` GET gets, nothing more. |
| An anonymous caller is let in where sign-in is required. | The `/api/` edge refuses anonymous callers in JWT mode and in any mode with a declarative ACL (`attachACLRequest`: 401 for an unnamed stamp) before `Watch` runs (AC 2). `Watch` does not widen the edge. |
| Anonymous callers exhaust server resources. | Unlike `_events`, a watch round reads through the loopback itself, so its reads are not shared between connections or paced by the transport. Many anonymous watches (the total cap does not apply to them) would turn one write into that many concurrent reads. `liveHub.watchRounds` bounds the loopback reads of watch rounds in flight across every watch to 4, per read, so a round that blocks on its client holds no slot (AC 5); the gantt cap bounds all anonymous callers together. |
| Several instances, slow shared store. | The bound is per process: each instance runs at most four watch-round reads at once, so N instances run at most 4N against the shared store; reads go through the normal handlers and their store timeouts. With a slow store, reads wait for a slot and other watches' rounds queue behind them; a watch whose request ends while waiting gives up its wait. Hub replays (`liveHub.slots`) and ordinary requests do not share this semaphore, so watch rounds cannot starve them. |
| A refusal message leaks data. | Refusals are typed errors naming the reason, no entity data. |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see the acceptance criteria; each names its test. The edge
tests go through the real router (`NewRouter`) with the JWT gate and with a
declarative ACL, not a stub edge.

**Edge Cases:**
- Context with the edge mark but no stashed principal: refused with
`errWatchNoStash`.
- A watch that ends while its read waits for a slot: the read fails and
Watch returns nil.
- Stale edge mark (over one minute): refused, unchanged.
- Expired credential: refused, unchanged.

**Negative Tests:** AC 2 and AC 3.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** low. The change aligns `Watch` with an existing, reviewed stream.
Effort: s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] N/A - Internal seam between rela and its UIs; DEC-QN21QLD and the
`Host.Watch` godoc are the documentation.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-7BATSN9, RR-44G833A, RR-9XGUF0W, RR-KVJ5EII,
RR-1KJYIX3, RR-OYWNK3R, RR-YRTK85G, RR-MIQ4IBK, RR-OOWZ5HZ (design and code
reviewed together, because the code existed; all significant findings addressed)

Disclosure: the code was written during the Halyard port (local branch
`jv/halyard-port`, decision D22 of its review log) before this ticket existed.
This ticket and the review are done before the PR.
