---
id: PLAN-MJPYF12
type: planning-checklist
title: 'Planning: Per-row allowed transitions on list rows'
started: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `_transitions` on list rows for state-machine properties named in `?field_verdicts=`; one bind per page per type for transition `when:` traversals. Out: per-page capability classes (option B), store-compiled classes (option C), SPA board changes.

**Acceptance Criteria:**
1. A list with `field_verdicts=status` gives each row `_transitions.status` equal to the GET verdicts (TestQueryBudget_ListRowTransitions).
2. Store calls are equal at 10 and 50 rows and scale-free over store size (same test).
3. A primed page binds once per type; `EnforceUpdate` still binds live (TestPrimeTraversals_OneBindPerPage).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: options compared in session with the user, who chose per-row)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal affordance wiring)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `?field_verdicts=` (internal/httpapi/rowfields.go), `PolicyResolver.PrimeTraversals` (internal/affordances/traversal.go), `TransitionVerdicts` / `computeTransitions` on GET.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `Transitions.PrimeTraversals` binds every traversing `when:` of a type's machines for the page ids and stores the answer per row on ctx; `Performable` uses it when present. `primeRowFields` calls it when `field_verdicts` is set; `attachRowFields` adds `_transitions` for the named properties via `computeTransitions`. Rejected: B (only shrinks payload, second wire shape), C (subject-aware guards and non-lowerable `when:` need a Go fallback).

**Files to modify:** internal/flowcfg/transitions/{prime.go,resolve.go}, internal/affordances/resolver.go, internal/httpapi/{rowfields.go,affordances_policy.go}, docs/data-entry/api-reference.md.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** `field_verdicts` query names, capped at 16; unknown names are ignored.

**Security-Sensitive Operations:** Threat model: (1) value leak of a hidden machine field: `computeTransitions` omits a property the field verdicts hide; (2) row existence: rows are already row-gated before serialization; (3) `related()` in `when:` reads raw edges, the same accepted disclosure as GET `_transitions` (load-time `TraversingWhens` warning); (4) guard bypass: none, the list is a UI hint and the write re-authorizes; (5) cost DoS: page-batched, pinned by a budget test; (6) no user Lua on the read path, `when:` is the predicate engine.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see acceptance criteria.

**Edge Cases:** faced rows are not primed and fail the precondition live; bind error is stored per row and fails closed; terminal states give an empty list.

**Negative Tests:** guarded reopen is listed and refused; precondition-failing close is refused.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A stale memo used by a write; mitigated by `EnforceUpdate` never reading it (tested).

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/data-entry/api-reference.md (field_verdicts section).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Options A/B/C reviewed with the user in session; code review run on the diff.
