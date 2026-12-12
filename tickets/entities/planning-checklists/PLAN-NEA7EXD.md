---
id: PLAN-NEA7EXD
type: planning-checklist
title: 'Planning: related() without type= on a union-target relation'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `related(entity, 'rel')` and `related(entity, {'a', 'rel'})`
without `type=`, where the LAST hop's far side declares several types and the
traversal has no property constraint (an `id` constraint is allowed; it
constrains the endpoint, not a property). It expands to one traversal per target
type, each with `type=` set, answered on its own and ORed. Out: an intermediate
union hop (still refused: only the last hop can name a type); an untyped union
hop with property constraints (still refused, error suggests one `related(...,
{type=...})` per type joined with `or`); write-enforced relation rules
(`internal/writerule`, keep `ResolveTraversal`'s strict refusal); `visible:`
`when:` (refused at load, pointing to `type=`).

**Acceptance Criteria:**
1. A validation-rule condition `related(entity, 'rel')` on a union target loads and matches a row related to any target type; a hidden endpoint does not count.
2. A list condition with it lowers to an `or` of per-type traversal leaves, and `not related(...)` lowers to `not (or ...)`.
3. A `visible:` `when:` with it fails policy load with an error naming the relation and suggesting `type=`.
4. With a property constraint, or on an intermediate hop, it stays refused, and the property-constraint error suggests the `or` form.
5. Index derivation derives nothing for it (no property constraint, so nothing to index) and never errors.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: approach chosen by the user in the ticket)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal to rela's predicate layer)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `predicatefns.ResolveTraversal` is the one walk shared by validation, lowering and index derivation; the expansion builds on it rather than adding a second walk.
- `store.Cond` already supports `or` over relation leaves (`queryplan.LowerCondition`), so the lowered form needs no new store capability.
- `relresolve.Answer` already answers one gated query per distinct spec.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `predicatefns.ExpandTraversal(meta, fromType, spec)` returns the specs that answer `spec`: `[spec]` normally, or one spec per target type with `EntityType` set when the last hop is an untyped union and `spec.PropNames()` is empty. `ResolveTraversal` itself stays strict, so every caller that needs one target type (writerule, rollup, notify, affordances warnings) keeps refusing.
- `ValidateTraversals` validates each expanded spec.
- `relresolve.Answer` answers each expanded spec through its own gate (`TraversalHop.EntityType` set per hop) and stores the OR under the original spec's key, which is what `Answers.For` looks up.
- `queryplan` lowerer: a traversal leaf with several expansions lowers to `CondOr` of per-type `CondRelated` leaves; the existing limits check counts each leaf.
- `queryplan.LowerScope` declines a traversal that expands; `affordances.requireLowerable` reports it with a message pointing to `type=`.
- Index derivation: an expanded traversal has no property constraint, so it derives nothing; `traversalIndexTarget` already returns nothing on a resolve error. Documented in the godoc.

Alternatives rejected: making `ResolveTraversal` return several targets would
change all ~10 callers and risk one silently picking the first type.

**Files to modify:** internal/predicatefns/traversal.go,
internal/relresolve/relresolve.go, internal/queryplan/conditionlower.go,
internal/queryplan/scopelower.go, internal/queryplan/traversal.go (godoc),
internal/affordances/searchscope.go, tests next to each,
docs-project/entities/guides/GUIDE-schema.md.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Operator-authored conditions (schema, data-entry
config, acl.yaml, flows.yaml) and MCP/CLI list conditions. The expansion is
allowed only for the exact shape above; everything else keeps today's refusal.

**Security-Sensitive Operations:** The ACL traversal gate. Each per-type hop
passes the gate with its own `EntityType`, so a type the principal cannot read
contributes no match (`ErrTraversalDenied` → empty), and any other gate error
fails the whole answer. `visible:` conditions refuse the shape, so the
field-scope compilation never sees an `or`.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. predicatefns: ExpandTraversal / ValidateTraversals accept the untyped union and return one spec per type.
2. relresolve: Answer ORs per-type answers; a gate that denies one type still matches through the other; a gate error fails.
3. queryplan: LowerCondition yields an `or` of per-type leaves; negated form; LowerScope declines.
4. affordances: a `visible:` `when:` with the shape fails load naming `type=`.

**Edge Cases:**
- `id` constraint with untyped union: allowed, each per-type hop carries the endpoint id.
- `current_user.id` on `id`: bound before expansion.
- Chain whose earlier hops are single-target and last hop union: allowed.

**Negative Tests:**
- Property constraint on untyped union: refused, error mentions `or`.
- Intermediate union: refused as today.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- A consumer that validates via `ValidateTraversals` but answers via `ResolveTraversal` directly would now fail at run time. Mitigation: audited every caller; answering goes through `relresolve.Answer`/`Hop` (expanded first) or `LowerCondition` (expanded), `visible:` refuses at load, and writerule compiles with its own strict check. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- GUIDE-schema.md, the `related(...)` constraints paragraph: say `type=` may be left out on the last hop when no property is constrained.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-KC6CU6O (minor), RR-LUTA65B (minor), RR-U8HI7HN
(nit); no critical or significant findings.
