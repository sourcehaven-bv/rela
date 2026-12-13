---
id: PLAN-L7ULYJV
type: planning-checklist
title: 'Planning: Validation relations: rule counts content edges on every face'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: outgoing counts of a validation rule's `relations:` block. Also the stale
"no edges" texts about historical subjects (GitHub issue 403). Out: incoming
counts, which stay entity-level because an edge has no head face; `related()`;
`per:` row picking.

**Acceptance Criteria:**

1. On a row on face F, an outgoing constraint counts identity edges plus F's
content-scoped edges: `min: 1` with a draft-only edge passes on the draft and
fails on the published face; `max: 0` is the reverse.
2. `per: entity` counts the edges of the one row it judges.
3. Incoming counts and faceless types give today's result.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small change with prior art)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal logic)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: rela-specific face model)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**

- `entity.Ref.OwnsEdge` (TKT-V50AVOO) holds the rule.
- `analyze cardinality` counts content-scoped relations per face
(internal/schema/cardinality.go `perFace`), as does the `max_outgoing` write
gate (internal/entitymanager/cardinality.go `sameTail`).
- The guide already says incoming counts are entity-level.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

- `validation.Graph.RelatedEntities` takes `entity.Ref` instead of an id.
- `validationgraph` skips an outgoing edge the row does not own. The store
query is unchanged: one face filter cannot express "empty or F".
- `validationgraph.Reader` and `lua.EntityReader` require
`ListRelationsStrict`; every production reader has it.
- Correct the docs on `Related`, `Graph` and `checkRelationConstraint`.
- Rejected: counting distinct targets across faces. It hides a face that lacks
the edge, and disagrees with `analyze cardinality`. The two agree for edges
whose tail fits the relation's scope; a misfit tail counts as `has_relation`
counts it.

**Files to modify:**

internal/validation/{graph,validation}.go, internal/validationgraph/, their
tests, internal/lua/deps.go and test readers, the RelationConstraint godoc in
internal/metamodel/types.go, GUIDE-schema, GUIDE-acl-security and the generated
docs, internal/affordances/historical.go.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**

No new input. The face comes from the stored row being judged.

**Security-Sensitive Operations:**

No write is gated: the loader refuses `relations:` on an enforced rule. Only
reports and CI verdicts change. The count reads `ListRelations`, which hides
edges when the access check faults, so `max: 0` can pass (pre-existing). The
count moves to `ListRelationsStrict`, which returns the fault, as `analyze
cardinality` does.

Disclosure threat, found in code review (RR-85CONB1): a gated read fails only
where a hidden row may exist. A failure reported per entity would show an HTTP
or MCP reader which entity has an edge to a hidden row. Mitigation: one fixed
message per rule, the rule's other findings dropped, and the cause only in the
server log. What remains visible is that some read of that relation type failed.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**

Store-backed table test in validationgraph over identity, draft and published
edges for each row and direction; a rule-level test for min and max per face and
for `per: entity`.

**Edge Cases:**

Zero face; two edges to one target from two faces; a dangling target on another
face (must not count toward `max`).

**Negative Tests:**

A draft-only edge does not satisfy `min: 1` on the published face. An edge read
error is still reported.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**

Existing projects can see new `min:` findings and lose `max:` findings on faced
types: upgrade note in the guide. Effort: s.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**

GUIDE-schema (Relation Cardinality Validation, `per: entity`),
GUIDE-acl-security.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** two significant (the `enforce:` claim, the strict
read), folded into the sections above; minor ones cover docs and tests.
