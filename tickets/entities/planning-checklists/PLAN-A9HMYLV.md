---
id: PLAN-A9HMYLV
type: planning-checklist
title: 'Planning: Batch the read check on relation endpoints in rename and delete'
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

In: a store method that answers several per-type face matches in one call
(native single statement on pgstore and sqlitestore, a loop on fsstore and
memstore); `Declarative.ReadableFacesByType`; `faceReadGate` in entitymanager
switched to it; `edgeVisibility.load`/`seed`, `readableRows` and
`visibleEndpoint` use it.

Out: moving the other per-type callers (visibility `PolicyReader`, `batch.go`,
`EndpointsReadable`, httpapi `conflict_gate`, affordances `rowrefs`) to the new
method. That is a follow-up ticket. TKT-7SI6QA (field-level `related()`
traversals) and TKT-LMG1SF (cardinality counts) are separate.

**Acceptance Criteria:**
1. A delete under a relation-scoped read grant makes the same store calls with
10 and with 50 incident relations (`storetest.Counting` budget test).
2. The batch answers exactly what per-type `MatchingFaces` answers, on every
backend (conformance test).
3. `hidden_write_errors_test.go` and the existing entitymanager ACL tests stay
green.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: the options were discussed and chosen in the session; no new subsystem)
- [x] ~~Searched for existing libraries~~ (N/A: internal query batching)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: the codebase already holds the pattern)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `acl.Request.ReadableFacesMany` (`internal/acl/faceverdict.go`) batches one type.
- `visibility.Resolver.EndpointsReadable` (`internal/visibility/endpoints.go`) applies the same edge rule with one check per type.
- pgstore and sqlitestore `graphSourcePrefixed` already let several graph sources share one statement (roll-up path steps, visible-search field grants).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

- `store.FaceProbe{Query GraphQuery; IDs []string}` and
`GraphQueryer.MatchingFacesBatch(ctx, []FaceProbe) ([]map[string][]entity.Face,
error)`, answers aligned with the probes, each exactly
`MatchingFaces(probe.Query, probe.IDs)`. `store.MatchingFacesEach` is the loop
that fsstore, memstore and the test wrappers use.
- pgstore and sqlitestore render one `UNION ALL` statement: one branch per probe
via `graphSourcePrefixed` with prefix `p<i>_`, selecting `<i>, e.id, e.face`.
sqlitestore falls back to the naive answer for any probe its builder cannot
render, and puts the rest in one statement.
- acl: `readableFacesMany` is split into compose (the per-type gate query, or a
uniform verdict) and answer. `ReadableFacesByType(ctx, r, idsByType)` (package
function; `Request` is at its plimsoll line) composes every type, sends the
per-row ones to the store in one call, and returns `map[type]FaceVerdicts`.
`Declarative.ReadableFacesByType` resolves the bound Request first, like
`PermitsReadFace`.
- entitymanager: `faceReadGate` becomes `ReadableFacesByType`. `load` groups its
header rows by type and makes one gate call.

Alternatives (discussed with Jeroen): per-type loop only (1 + T round trips);
injecting visibility's `EndpointsReadableErr` (reads outside the manager's
transaction, extra wiring, `seed` does not fit); composing the gate query in
entitymanager (copies acl internals).

**Files to modify:** `internal/store/graphquery.go`,
`internal/store/{pgstore,sqlitestore,memstore,fsstore}/graphquery.go`,
`internal/store/storetest/{counting,breadth}.go` + conformance,
`internal/appbuild/gatedgraphquery.go`,
`internal/acl/{faceverdict,declarative,graph}.go`,
`internal/entitymanager/{hiddenedges,manager}.go` and the test fakes.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Ids come from stored relations, types from
stored headers, gate queries from the compiled `acl.yaml`. No caller input
reaches the SQL text: ids and types are bound parameters; CTE prefixes are
generated from the probe index.

**Security-Sensitive Operations:** This is the row read gate. Threat model:
- *A row judged by another type's gate* (wrong verdict, information leak).
Each branch filters `e.type = $type`, answers are keyed by probe index, CTE
names carry a per-probe prefix. A conformance test compares the batch with
per-probe `MatchingFaces` on every backend, with two probes of different gates
over overlapping ids.
- *Fail open on error.* Any error fails the whole call; entitymanager already
treats an undecided edge as hidden and logs the cause.
- *Missing or foreign Request.* `Declarative.ReadableFacesByType` uses
`RequestFrom`, so it fails closed like `PermitsReadFace`.
- *Silent no-gate in tests.* An ACL fake with only `PermitsReadFace` would no
longer satisfy `faceReadGate` and would count as "no read policy". All fakes are
updated; production uses `*acl.Declarative`.
- *Resource use.* Branches grow with distinct endpoint types (bounded by the
schema); ids are one array parameter per branch.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. Budget: `Counting` store behind the manager and the Declarative; relation
grant on the endpoint type; delete an entity with 10, then 50, hidden and
visible relations; `Calls()` equal.
2. Conformance in `storetest` for every backend: batch == per-probe answers.
3. acl unit test: `ReadableFacesByType` == `ReadableFacesMany` per type, mixed
global, none and relation-scoped types, one store call.
4. Existing `hidden_write_errors_test.go`, rename/delete ACL tests.

**Edge Cases:** empty probe list; probe with no ids; same id in two probes; type
with no grant; global grant; `type@face` allowlist; unknown id.

**Negative Tests:** store error propagates; no Request on ctx gives
`ErrNoIdentity`.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** SQL drift between the single and batch builders; mitigated by
building each branch with the same `graphSourcePrefixed` and the differential
conformance test. Effort: m.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: internal change)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: internal change)

**Documentation Impact:** N/A - Internal change, no user-facing docs needed.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-FC5QN1L (sqlite trial render per probe),
RR-YE5OT14 (validate every probe), RR-OET6HX7 (plimsoll directives), RR-HRHZPSB
(base store, not Tx; unchanged), RR-4G494VO (Breadth records ids).
