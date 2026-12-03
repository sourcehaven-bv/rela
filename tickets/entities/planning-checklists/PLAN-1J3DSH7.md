---
id: PLAN-1J3DSH7
type: planning-checklist
title: 'Planning: Live views: delta frames for list subscriptions'
started: "2026-12-03"
status: done
---
<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: opt-in `mode: delta` on live list subscriptions, `live:delta` frames, docs. Out: type-scoped rounds (TKT-DCTN93X), SPA use of delta mode, cursors across reconnects.

**Acceptance Criteria:**
1. Delta mode accepted on list paths only (TestLiveDelta_PutValidation).
2. First frame is a reset; later frames carry changed, added, removed rows, order and head (TestLiveDelta_ResetThenChanges, TestDiffLiveRows).
3. Hidden row changes and hidden field changes send nothing; a row that becomes hidden is removed by its sent key (TestLiveDelta_ACL).
4. Undiffable bodies fall back to live:changed and the next diffable replay resets (TestLiveDelta_UndiffableFallsBackThenResets, TestBodyCaptureCap).
5. Overload fallback is quiet and pending (TestLiveDelta_FallbackQuiet).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: RES-YX09WX4 and the options discussion with the user cover it)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: extends the in-house live-views hub)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: same diff-by-key model as Phoenix LiveView streams; the hub decides the shape)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-YX09WX4 (server-driven UI spike)

**Existing Solutions:**

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
See .ignored/delta-design.md, as revised by the design review: replay worker parses the gated list body into shared immutable liveRows keyed by `_self`; commit stores the pointer; the stream drain diffs against a per-sub liveSent owned by the stream goroutine.

**Files to modify:**
internal/httpapi/live.go, live_delta.go (new), live_served.go, watcher.go, tests; docs/data-entry/api-reference.md; GUIDE-acl-security.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
`mode` from the PUT body: allowlist (notify, delta); delta only on the list shape; else 400 invalid_mode. Path parsing unchanged (parseLivePath).

**Security-Sensitive Operations:**
Frames carry row data: rows come only from the gated replay as the subscriber; removals only name keys the same stream sent; served-record path skips delta subs.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
See acceptance criteria; each names its test.

**Edge Cases:**

**Negative Tests:**

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
Memory per subscription: body cap 1 MiB, shared per pair, dropped at drain. Lock hold: parse in the worker, diff outside c.mu.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-J46SRE2, RR-J0XVA54, RR-E5A1LWH, RR-XGDA52H, RR-ZGPZO8V, RR-YE0LMQL, RR-QQYUPY8, RR-CO9SHFN, RR-748U41Z, RR-K26YM1Y, RR-TRQ7UKH, RR-1W2NG40
