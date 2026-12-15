---
id: PLAN-2A098YO
type: planning-checklist
title: 'Planning: Answer the read paths'' per-type row gate in one store call'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: every read path that loops `ReadableFacesMany` over the distinct types of a
row set.
- visibility: `Resolver.gateHeaders` (behind `EndpointsReadable`, `EndpointsReadableErr` and the batch reads in `batch.go`), `PolicyReader.permittedFaces`.
- httpapi: `conflictsReadable`, `filterVisible`, the views frontier gate, `gateLoadedEntities`, `gateOriginSources`.
- affordances: `primeRowRefs`.

Out:
- Single-type callers (`resolver.go` one id; `PermitsReadFace` callers). They already make one call.
- The face-set lookup (`ReadableFaces`) stays per type. It reads policy only and makes no store query.

**Acceptance Criteria:**
1. Each in-scope path makes one row-gate store call for a row set over several relation-scoped types.
2. Verdicts are unchanged.
3. A gate error still fails closed.
4. Every existing visibility and httpapi test stays green.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: mechanical follow-up to TKT-8HYMJN6)
- [x] ~~Searched for existing libraries~~ (N/A: in-repo seam)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: in-repo seam)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `acl.ReadableFacesByType` and `Declarative.ReadableFacesByType` (TKT-8HYMJN6) answer the batch in one `MatchingFacesBatch` call.
- `visibility.FaceGate` and `FaceSetGate` set the precedent for an optional, type-asserted extension of `RowGate` (faceset.go).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

1. Add the optional interface `visibility.BatchRowGate` with `ReadableFacesByType(ctx, idsByType) (map[string]acl.FaceVerdicts, error)`.
Add the helper `visibility.RowVerdictsByType(ctx, gate RowGate, idsByType)`.
It uses the batch method when the gate has one. Otherwise it loops
`ReadableFacesMany` in sorted type order and joins the per-type errors with
`errors.Join`. Either way the result holds every answered type, also on error.
2. Implement the batch method on the production gates:
   - `DeclarativeGate`: `RequestFrom`, then `acl.ReadableFacesByType`.
   - httpapi `aclReadGate`: `acl.ReadableFacesByType` on its request.
   - httpapi `ctxRowGate`: the helper over `readGateFromContext(ctx)`.
Nop and deny gates and the test doubles use the fallback. They make no store
query.
3. Rewrite each in-scope loop as one helper call. On error, the result still holds every answered type (`acl.ReadableFacesByType` keeps the fixed-verdict types when the batch fails), and each path applies its existing fail-closed rule only to the unanswered types.
   - Lenient callers log once and drop the unanswered types.
   - Strict callers (`conflictsReadable`, `EndpointsReadableErr`) return the error.
   - `gateHeaders` makes the batch call first, then the face-set lookup per type. `onGateErr` runs once per type that is unanswered or whose face set failed.
4. `primeRowRefs` calls `acl.ReadableFacesByType` directly, because it holds an `*acl.Request`. It memoizes a type the call left unanswered as unreadable, so the page asks the store once on a gate error.
5. Guards against a silently lost batch method:
   - compile checks on `DeclarativeGate`, `ctxRowGate` and `aclReadGate`;
   - a test that the gate the request carries is a `BatchRowGate`;
   - store-call budget tests in visibility and httpapi.

Alternatives rejected:
- Widen `RowGate`. About 35 test doubles would each need the method, for a property only the production gates have.
- Keep per-type calls and parallelise them. That makes T round trips and T times the pool use, and adds concurrency on the read path.

**Files to modify:**
- `internal/visibility`: `visibility.go`, `adapters.go`, `batch.go`, `endpoints.go` (doc), `policyreader.go`, `tracer.go` and `luareader.go` (docs).
- `internal/httpapi`: `readgate.go`, `visibility_adapters.go`, `conflict_gate.go`, `visiblereader.go`, `views.go`, `viewworld.go`, `history_origin.go`.
- `internal/affordances/rowrefs.go`.
- Tests and golden files.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** The ids come from stored rows and headers, as
before. No new input. SQL stays parameterised (TKT-8HYMJN6).

**Security-Sensitive Operations:** This is the read-side row gate.
- Threat 1: a type left out of the batch answer reads as readable. Mitigation: every caller looks up `verdicts[typ].For(id)`. A zero `FaceVerdicts` admits no face, so a missing type is denied.
- Threat 2: an error widens visibility. Mitigation: a type the gate left unanswered is denied. Only answered types survive an error, as per-type isolation does today.
- Threat 3: a missing Request. Mitigation: `DeclarativeGate` and `acl.ReadableFacesByType` return `ErrNoIdentity`, as before.

Logs keep today's fields (type and count) and include no ids.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. Visibility budget: a `DeclarativeGate` over a `storetest.Counting` store, with relation-scoped grants on three types.
   - `EndpointsReadable` over relations between those types makes exactly one `MatchingFacesBatch` call and no `MatchingFaces` calls, at 10 and 50 relations.
   - `PolicyReader` listing does the same.
2. Helper: a plain `RowGate` takes the per-type fallback, and an error for one type leaves the other types answered (`TestResolver_ResolveHeadersRowGateErrorHidesOnlyItsType`). The batch path keeps the fixed-verdict types next to the error (`TestReadableFacesByType_FailedBatchKeepsFixedTypes`).
3. httpapi: golden files show the store-call change with equal or lower totals. The existing conflict, history-origin and view gate tests stay green.
4. affordances: the existing row-ref tests pass, and one test counts a single gate store call for two target types.

**Edge Cases:** an empty map gets no call; a type with no ids; a nil gate result
for a type (denied); a family stored under two types (dropped before the gate,
as today).

**Negative Tests:**
- A gate error drops only the unanswered types, on the batch path and the per-type fallback (`testFilterGateError`, `TestResolver_ResolveHeadersRowGateErrorHidesOnlyItsType`).
- `EndpointsReadableErr` returns the error.
- No Request gives `ErrNoIdentity`.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- A test double that asserts per-type error isolation. Mitigation: the rule stays per type, since only unanswered types drop. `testFilterGateError` runs on the batch path and on a per-type gate, and the rule is in the doc comments.
- Effort: m.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: internal performance change)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** N/A. Godoc on `RowGate`, `BatchRowGate` and the
changed functions only.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-0105LUO, RR-3TLAM2P, RR-4RAU4TL, RR-DH28VVL,
RR-UOR5HKV, RR-UV1VJLG, RR-WBW1MF8 (all addressed; see their resolutions).
