---
id: PLAN-WDG8SAF
type: planning-checklist
title: 'Planning: Transition and trigger related() refuse faced rows'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: state-machine transition `when:` with `related(...)` on a row on
a named face (`transitions.bindTraversals`, `PrimeTraversals`, `primed`), served
in `_transitions` and enforced on write, and trigger `when:` (`triggers`
compile). Out: the gated traversal; historical subjects.

**Acceptance Criteria:**
1. A transition whose `when:` uses related() is performable on every face of
an id exactly when it is on the id, both in Performable and EnforceUpdate.
2. Priming covers faced rows, once per id, for traversals and edge counts.
3. A trigger `when: related(...)` fires on a faced row as on the id.
4. ...

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small change)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal logic)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: rela-specific face model)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A (same argument as TKT-IASYDD4)

**Existing Solutions:** TKT-IASYDD4 and BUG-8KDJRFP lifted the same refusal for
ACL grants and validation; their design reviews confirmed that the store answers
identity edges per id on every backend. Both surfaces here use the ungated
binder (`appbuild.ungatedBinder`, `buildAutomation`) and refuse content-scoped
hops at load (`traversalProblems`, `checkTraversals` via `ValidateTraversals`).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- transitions: drop the face case in `bindTraversals`, the face skip in
`PrimeTraversals` (dedupe ids), and the face check in `primed`.
- triggers: drop the face check in the compiled `when:` evaluation.
- Refuse `related(...)` on a trigger fired only by a copy into a new entity,
like `on.created` (design review).
- The `GateTraversal` doc and the count functions go to a follow-up ticket.
- Guides: schema "Where related works" and the ACL guide sentence.

**Files to modify:** internal/flowcfg/transitions/{enforce,prime}.go,
internal/flowcfg/triggers/ compile.go, internal/acl/traversal.go (doc), tests,
two guides, docs/.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** schema.yaml state machines and flows.yaml
triggers: operator config, validated at load. No new input.

**Security-Sensitive Operations:** A transition `when:` gates a write. On faced
rows it now allows what the operator wrote instead of refusing. Served
`_transitions` and enforcement use the same `bindTraversals`/`primed` path. A
trigger now fires on faced rows where its `when:` holds; its `faces:` scope
still limits which faces it sees.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** Transitions: Performable and EnforceUpdate on draft and
published rows, related and unrelated ids, primed and live. Triggers: engine
test with a faced row firing and not firing.

**Edge Cases:**
- Two faces of one id in a primed page: one id in the bind.
- Bind error: refused on every face.
- `not related(...)` transition: passes where the relation is absent.

**Negative Tests:** Unrelated id refused on every face; bind error refuses.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Operators relying on the refusal on faced rows: upgrade note. Effort:
s.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** GUIDE-schema.md "Where related works" and the ACL
guide sentence on transitions; upgrade note.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-5AU161J, RR-PJ69BRN
