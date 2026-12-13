---
id: PLAN-HNZBLKY
type: planning-checklist
title: 'Planning: has_relation and count_relations count edges from every face'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `has_relation` and `count_relations` in ACL grant `when:`
(affordances bindings) and transition `when:` (live, batch and primed). Out:
`related(...)` (identity edges only, unchanged); the `GateTraversal` named-face
refusal, which I check and either correct the doc of or file.

**Acceptance Criteria:**
1. On a row on face F, the functions count identity edges plus F's
content-scoped edges, never another face's: a draft-only edge counts on the
draft and not on the published face.
2. A faceless row counts as today.
3. Primed and live counts agree per face (Performable primed, Performable
live, EnforceUpdate), and an ACL grant agrees with them.
4. ...

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the guide settles the meaning)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal logic)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: rela-specific face model)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** GUIDE-schema defines a content-scoped edge as belonging
to one state on its source side, and worlds serve a face its own content edges.
`entity.Relation` carries `FromFace`; `store.RelationQuery.FromFace` filters by
equality only, so the lookups read the id's outgoing edges and keep tail "" or F
in Go.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `affordances.RelationLookup.OutgoingCounts` and
`transitions.GraphLookup.OutgoingCounts` take `entity.Ref` (id and face).
- `OutgoingCountsBatch` takes refs and returns counts per ref, from one query
over the distinct ids.
- transitions priming: traversal answers stay per id; counts are memoized per
ref.
- Implementations: appbuild `storeRelationLookup` and `transitionGraph`,
httpapi `storeRelationLookup`, and the test stubs. One shared tally helper
(count an edge when its tail is "" or the judged face).
- `OutgoingCounts(ctx, entity.Ref) (map[string]int, error)`; host functions
return the error so the verdict is refused.
- The tail decides: an edge counts when its tail is empty or the judged face.
The write path validates tails against the relation scope
(entitymanager/cardinality.go validTail), so the tail is trusted.
- Guides: what the functions count; upgrade note (negated conditions widen;
an identity link on a faced entity is judged per face).
- Follow-up ticket: the validation `relations:` rule counts every face.

**Files to modify:** internal/affordances/bindings.go,
internal/flowcfg/transitions/{transitions, predicate,prime}.go,
internal/appbuild/{relationlookup,transitions}.go,
internal/httpapi/affordances_policy.go, other lookup implementations and test
stubs, two guides.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** No new input; the face comes from the stored
row.

**Security-Sensitive Operations:** ACL grant and transition verdicts.
`has_relation` narrows on faces that lack the edge; `not has_relation` widens
there. Both follow the documented data model: a content edge on the draft does
not describe the published face. Design review: both lookups skip store errors
and return partial counts, so `not has_relation` can pass after a failed read
(significant, pre-existing). Fixed here: `OutgoingCounts` returns an error and
the host functions refuse the grant or transition, as `related()` does.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** Lookup unit test over a store with identity, draft-tailed
and published-tailed edges; transitions test with primed, live and enforce on
both faces; an affordances grant on both faces.

**Edge Cases:**
- Faceless row (face ""): identity edges only, as today.
- Two faces of one id in a primed page: one query, separate counts.
- Unknown face: identity edges only.

**Negative Tests:** A draft-only edge does not satisfy has_relation on the
published face.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** `not has_relation` conditions on faced types pass where only another
face has the edge: upgrade note. Effort: m (interface change across
implementers).

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** GUIDE-schema (Where related works; content scope) and
the ACL guide; upgrade note.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** <!-- List review-response IDs, e.g., RR-xxxx -->
