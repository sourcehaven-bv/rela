---
id: PLAN-92H0MOU
type: planning-checklist
title: 'Planning: Select a named view on _views with ?view='
started: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: `?view=<name>` on `GET /api/v1/_views/{type}/{id}`, errors, docs. Out: selecting the synthesized default by a reserved name (validation allows one view per type, so the default is what a type without a view gets); the side panel route; SPA changes.

**Acceptance Criteria:**
1. No `view` param: response identical to today (existing views_test cases pass unchanged).
2. `?view=<configured view for type>`: 200 with that view's sections (test).
3. `?view=nope`: 404 `view_not_found`, detail names the view (test).
4. `?view=<view for another type>`: 400 `view_type_mismatch` (test).
5. `?view=` empty or `?view=a&view=b`: 400 `invalid_view` (test).
6. Hidden entity with a valid view: 404 `not_found`, same as without `view` (test).

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small change to one handler)
- [x] ~~Searched for existing libraries~~ (N/A: request routing within an existing handler)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations~~ (N/A: follows the in-repo query_scope/world parameter pattern)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
`?query_scope=` on lists (GUIDE-data-entry: undeclared name is a 400 naming it; repeated param refused). `findViewByEntityType` in default_view.go.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
Add `selectView(cfg views, meta, entityType, query) (ViewConfig, error)` in default_view.go: read `view` (refuse empty/repeated → `errInvalidView`), look up `s.Cfg.Views[name]` (missing → `errViewNotFound`), check `Entry.Type == entityType` (else `errViewTypeMismatch`); without the param fall back to today's findViewByEntityType/buildDefaultViewConfig. In handleV1Views, call it right after the entity-type check and before `gateViewEntry`, mapping errors to 400/404. Alternative rejected: checking after the gate (order would let the view errors be the visible answer for hidden ids, no benefit).

**Files to modify:**
internal/httpapi/views_handler.go, internal/httpapi/default_view.go, internal/httpapi/views_named_test.go (new), docs-project/entities/guides/GUIDE-data-entry.md, docs/data-entry.md

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
`view` query param: exact-match lookup in the operator's `views:` map (allowlist); invalid → 400/404 with the name, which is config and not secret.

**Security-Sensitive Operations:**
Threat model: T1 entity-existence oracle via view errors: view checks run before the entry gate and never look at the entity, so their answer is the same for hidden, missing and visible ids. T2 bypassing a view's gating: a named view runs through the same gateViewEntry + executeViewRef + section gating as the default; views have no per-view permission today, so nothing to skip. T3 running a view on the wrong type: refused by the type check, so a traversal designed for another type never runs on this entry. T4 injection: the name is only a map key.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
Criteria 1 to 6 map 1:1 to subtests in views_named_test.go over the existing views_test fixtures.

**Edge Cases:**
Empty value, repeated param, unicode/odd names (plain 404), name of a view for another type, hidden entry with valid view.

**Negative Tests:**
Unknown name 404, wrong type 400, empty/repeated 400, hidden entry 404 not_found.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
Low. Risk: a future change lets several views target one type and clients rely on `view`; this design already supports that. Effort: s.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
docs/data-entry.md via GUIDE-data-entry (views API section).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Self-review against /design-review: no critical or significant findings; the gate order (T1) was the main concern and is in the approach.
