---
id: PLAN-CV6ERRQ
type: planning-checklist
title: 'Planning: Rows: weighted roll-ups'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `times` and `scale` on a rows `sum`. Out: weighted count,
weighted sums over relations or records, filtering or sorting on the roll-up.

**Acceptance Criteria:**
1. `sum: price, times: qty` sums price × qty per row (TestRowsValue_Weighted).
2. `scale: servings` multiplies the total; no scale value means no value (TestRowsValue_Weighted).
3. Bad fields, types and misplaced keys fail at load (TestCompile_RowsRejects).
4. The value is withheld where the scale property is hidden (TestRollups_Rows).

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: RES-M4RSM7A covers rows roll-ups)
- [x] ~~Searched for existing libraries~~ (N/A: math/big already used)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: small extension)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-M4RSM7A

**Existing Solutions:** Extends `compileRowsColumn` and `Column.RowsValue`
(internal/rollup/rollup.go).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** See ticket Design. Alternative: a general expression
(`computed`-style) per row; rejected as it would need the predicate engine on
the read path for a common product.

**Files to modify:** internal/metamodel/rollup.go, internal/rollup/rollup.go,
internal/visibility/rollup.go, tests, GUIDE-schema.md.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Schema (operator config), validated at load.
Cell values parsed by ParseDecimal; bad cells skip the row.

**Security-Sensitive Operations:** Read gating: scale property added to
`columnShown`; inaccessible scale gives no value.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See acceptance criteria.

**Edge Cases:** missing factor, non-numeric scale, fractional integer scale,
negative values, product past int64.

**Negative Tests:** schema rejects listed in TestCompile_RowsRejects.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Decimal scale growth, bounded by three times fields. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** GUIDE-schema.md (docs/schema.md generated).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-QZ8VP0L and the scale review response, both
addressed.
