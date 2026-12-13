---
id: PLAN-224QDBF
type: planning-checklist
title: 'Planning: ACL grant related() refuses faced rows'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: ACL grant `when:` with `related(...)` (fields, visible, options,
relations) evaluated by `affordances.PolicyResolver.passes`, its priming
(`PrimeTraversals`), and the search field scope (`lowerWhen`), which must agree
with it (`TestSearchFieldScope_AgreesWithFieldVerdicts`). Out: state-machine
transition `when:` (`flowcfg/transitions`) and trigger `when:`
(`flowcfg/triggers`), which refuse faced rows the same way; a follow-up ticket
covers them. Historical subjects stay refused. The gated traversal
(`acl.Request.GateTraversal`) is untouched.

**Acceptance Criteria:**
1. A grant `when: related(...)` on a faced type applies to every face of an
id exactly when it applies to that id (FieldVerdicts on draft and published
rows, related and unrelated ids).
2. Priming answers faced rows once per id: two faces of one id cost one Bind
call and share the answer.
3. Search scope agrees with the verdicts for a faced type with a related()
grant, on memstore and pgstore.
4. A historical subject is still denied.
5. ...

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small change)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal authorization logic)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: rela-specific face model)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A (small change; the argument is settled in BUG-8KDJRFP)

**Existing Solutions:**
- BUG-8KDJRFP lifted the same refusal for validation rules.
- `acl.TraversalQuery` already selects candidates at every face
(TKT-7IZHP0 A12). Content-scoped hops are refused at load
(`predicatefns.refuseContentHops`), so a condition follows identity edges, which
belong to the id, not to a face.
- `storetest.runFacedFieldScope` already runs a `Related` grant over faced
rows on every backend.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `traversalFor`: drop the `e.Face != ""` refusal. The memo stays keyed by
type and id, so every face of an id shares one answer.
- `PrimeTraversals`: drop the face skip; collect each id once.
- `lowerWhen`: drop the faced-type refusal. The query already selects
`AllFaces` with no FaceIn, so a page filter can still AND it in.
- Update the godoc and the two guides. The ACL guide's upgrade note names
face-tailed edges left by a content-to-identity scope change (invisible to
related()) and that neighbour properties are read at every face.
- Correct the stale "default face's edges" reason in the transitions and
triggers comments; record the GateTraversal doc in TKT-1TVR82B.
- Search agreement test: a related() grant on the faced type, also through a
role held via role_relations.

**Files to modify:** internal/affordances/traversal.go,
internal/affordances/searchscope.go and their tests; GUIDE-acl-security.md,
GUIDE-schema.md, generated docs/.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** acl.yaml grants: operator config, validated at
load; content-scoped hops are already refused. No new input.

**Security-Sensitive Operations:** Authorization verdicts. On faced rows a grant
now allows what the operator wrote; today it silently denies. A `not
related(...)` grant also starts to apply. Both are the configured policy. The
one-bit disclosure of an ungated traversal is unchanged and documented. Served
verdicts, write enforcement and search all evaluate through the same resolver,
so they move together.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** One test per acceptance criterion: affordances unit tests
for 1, 2 and 4; the search agreement test plus storetest for 3.

**Edge Cases:**
- Two faces of one id in one primed batch: one answer, one query.
- A grant keyed to one face (`policy@draft`) with related(): applies on that
face only, with the id's answer.
- Bind error: every face of the id denies.

**Negative Tests:** Unrelated id denies on every face; historical subject
denies; Bind error denies.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- An operator relied on the silent deny on faced rows: an upgrade note in
the ACL guide says so.
- Search and verdicts diverge: pinned by the agreement test.
Effort: s.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** GUIDE-acl-security.md and GUIDE-schema.md (the refusal
lists), with an upgrade note.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-NXF9BOE, RR-K2P5CAY, RR-7YZXOB2, RR-52HSNG9,
RR-EZ6OED1, RR-2KNXWYL (all minor or nit; folded into the approach).
