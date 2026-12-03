---
id: PLAN-ZYIIUKE
type: planning-checklist
title: 'Planning: uihost: in-process API and live-watch seams for UIs'
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: two `uihost.Host` fields, `API` (an in-process `http.RoundTripper` over
`/api/v1` and rela's UI routes) and `Watch` (a live stream on the live hub);
their gates and tests; the DEC-QN21QLD amendment; the pkg API golden.

Out: the Halyard UI itself (S1), any new `/api/v1` endpoint, delta frames
through `Watch`, audit tool attribution for UI writes (S1 follow-up).

**Acceptance Criteria:**
1. A UI API handler (behind `/api/`) calls `Host.API` and gets the answer the
same GET would give its caller, with the caller's grants only.
2. `Host.API` called with a context that did not pass the `/api/` edge (a
`Mount` handler, `context.Background()`) answers 401 `api_edge_required` and
runs no handler, in JWT mode, header mode and open-ACL mode.
3. `Host.API` refuses a context whose edge mark is older than one minute, so
a long-lived stream context cannot be reused for reads.
4. `Host.API` serves `/api/v1/**` and the UI routes (`_sidebar`, ...), never a
UI's own `MountAPI` routes, never `_events`; other paths answer 404.
5. An answer over the body cap is an error, not a truncated body.
6. `Host.Watch` refuses a context without the edge mark or stashed principal,
invalid paths and keys, more than 16 subscriptions, and more than 64 per
identity, with typed errors.
7. `Host.Watch` calls `round` with the changed keys after a write that changes
a subscribed GET; the round context resolves identity afresh (a role removed
between rounds is seen in the next round).
8. `Host.Watch` returns at ctx end, at credential expiry and on a config
change.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A for this slice; the design and the review are in
`.ignored/halyard-rela/design.md` (local) and summarized here.

**Existing Solutions:**
- `liveReplayChain` (`internal/httpapi/router.go:725`): the in-process API mux
a live replay runs through. `API` reuses its shape: v1 routes plus gates.
- `replayHash` (`internal/httpapi/live.go:1034`): a replay runs on a fresh
context with `principal.With(owner)` and resolves identity through
`responseGates`. `Watch` rounds do the same.
- `liveHub.register/replace/baseline` and `handlePut` validation
(`live.go:245-475`): `Watch` reuses them; the PUT's validation loop moves to a
shared helper.
- `runSSELoop` (`watcher.go:519`): expiry timer and config-changed end.
- No library fits: the seam is internal wiring.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `apiEdge` mark: an unexported context value holding the time the request
passed the `/api/` edge. Set by a wrapper around `inner` in `NewRouter` (after
the JWT gate, principal stamp and ACL request), and by `Watch` for each round
context.
- `uiLoopback` (`internal/httpapi/uiloopback.go`): a `RoundTripper` whose
handler is `requireAPIEdge(responseGates(mux))`, where mux has
`registerAPIV1Routes` and `uiRoutes(a)`. `requireAPIEdge` refuses a missing or
stale mark with 401 before any handler. It buffers the answer in a recorder with
a 32 MiB cap and returns an `*http.Response`.
- `Watch` (`internal/httpapi/live_watch.go`): requires the mark and
`replayPrincipalFrom(ctx)`; validates subs with the helper shared with
`handlePut`; `register`, `replace`, `baseline`; then a loop on `c.wake()`, ctx,
the expiry timer and the broker's `config-changed`. Each wake takes the changed
keys and calls `round` with a context built like a replay's: detached values,
cancelled with ctx, `principal.With(owner)`, a fresh mark.
- `uihost.LiveSub{Key, Path string}` and errors `ErrWatchRefused`
(wraps the reason) in `pkg/uihost`.
- DEC-QN21QLD gets an amendment section.

**Alternatives rejected:**
- `Host.API` as `http.Handler` reusing `responseGates` only: re-resolves the
stamped principal for outer-mux callers (review C1).
- Subscribing through `/_events` via the loopback: the SSE handler is on the
outer mux and needs a real flusher (review S1).
- Halyard's in-process Hub for wakes: misses writes from other clients and
replicas, and has no caps (review S1, S4b).
- An out-of-process adapter: Origin, JWT header and headless `_config` gaps.

**Files to modify:**
- `pkg/uihost/uihost.go` (fields, `LiveSub`, errors)
- `internal/httpapi/uihost.go` (wire the fields)
- `internal/httpapi/router.go` (edge mark wrapper)
- `internal/httpapi/uiloopback.go` (new), `internal/httpapi/live_watch.go` (new)
- `internal/httpapi/live.go` (extract the subscription validation helper)
- tests next to each; `internal/archguard/testdata` pkg API golden
- `tickets/entities/decisions/DEC-QN21QLD.md` (amendment)

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- Request built by UI code (trusted linked code, DEC-QN21QLD): path limited by
the mux allowlist; identity only from the edge mark and the bound request.
- `Watch` subs: same `parseLivePath` allowlist and key pattern as the PUT.

**Security-Sensitive Operations:**
- Identity: `API` never resolves identity for a caller that did not pass the
edge; `Watch` rounds resolve like a live replay (already allowlisted path).
- Credential expiry ends `Watch`; the mark's age limit stops reuse of a
stream context.
- Errors: 401 body names the reason code only; replay errors go to the log.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. AC1: test UI whose MountAPI handler calls `API` for a list; two principals
with different grants see different rows (router-level test).
2. AC2: test UI `Mount` handler calls `API`; JWT-gated router, header-mode
router, open-ACL router: each answers 401 and a spy handler did not run.
3. AC3: context with a mark two minutes old → 401.
4. AC4: `/api/v1/_events`, `/api/halyard/x` (UI route), `/static/x` → 404; a
`_sidebar` call works.
5. AC5: handler writing past the cap → error.
6. AC6: table test of refusals.
7. AC7: Watch on a list; write through the manager; round called with the key;
remove the principal's role between rounds; the next round's API call sees the
narrowed grants.
8. AC8: cancel ctx; expiry in 50 ms; broadcast config-changed.

**Edge Cases:**
- Empty subs (allowed: Watch waits for expiry or config change).
- Duplicate keys, invalid key characters, `q` on a list path.
- Unknown principal (anonymous) is refused by Watch.
- Watch ctx cancelled during baseline.

**Negative Tests:** listed under AC2-AC6 and AC8.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Identity misuse through the loopback: mark gate plus tests in three
identity modes.
- Refactoring `handlePut` validation: covered by the existing live tests.
- pkg API change: golden update; additive fields only.

Effort: m.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] N/A - Internal change, no user-facing docs needed (godoc on `pkg/uihost`
and the DEC-QN21QLD amendment carry it)

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** go-architect review of the Halyard UI design
(2026-12-03): C1 loopback re-resolving identity, C2 stream identity and expiry,
S1 `_events` unreachable, S2 UI routes missing, S3 DEC-QN21QLD conflict, S4
missing threats. All folded into the approach above.
