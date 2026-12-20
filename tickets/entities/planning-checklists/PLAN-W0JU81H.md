---
id: PLAN-W0JU81H
type: planning-checklist
title: 'Planning: Roll-up avg function'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `avg` on a roll-up over related entities (via, one relation or a
path), in the generic fold, pgstore and sqlitestore, the compiler and the
loader. Out: along, via-with-condition and siblings roll-ups keep refusing avg;
the records avg is unchanged.

**Acceptance Criteria:**
1. `rollup: {via: x, avg: p}` loads for an integer p, or a decimal p with a
declared scale; the roll-up is decimal. Test: TestCompile_Avg.
2. Value = exact mean with the declared roll-up scale, else p's scale + 2
(integer: 2), rounded half away from zero; unreadable values not counted; no
values -> no value. Test: storetest avg on memstore, sqlite, postgres.
3. Gate before fold: hidden rows and hidden values are left out of sum and
count. Test: TestRollups_Avg.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small extension of an existing aggregate)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: big.Rat already used)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: in-repo pattern)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** Decimal sum fold (internal/store/rollup.go), records avg
scale+2 (internal/records/aggregate.go), sqlite split sum.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** store.RollupAvg with RollupQuery.Places; all backends
render through store.RollupMean. pg returns "sum,count"; sqlite folds decimal
values in Go and integers as split halves plus count. Rejected: a scale taken
from the data (varies with the values; design review RR-IGQVL93).

**Files to modify:**
internal/store/{rollup.go,rollup_along.go,pgstore/rollup.go,sqlitestore/rollup.go,storetest/rollup.go},
internal/rollup/rollup.go, internal/metamodel/rollup.go,
internal/visibility/rollup.go, GUIDE-schema.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Schema config only; compiler checks types and
scale; store validates Places.

**Security-Sensitive Operations:** Read-side aggregate: rows gated in the store
before the fold, the averaged property is in Reads so a hidden value never
folds, per-reader, never stored.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see acceptance criteria.

**Edge Cases:** Empty set, malformed values, negative mean, mean rounding to -0,
list values.

**Negative Tests:** Integer roll-up type, string property, decimal without
scale, unknown property, Places < 0, missing Value.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Backend divergence: one renderer, conformance suite on three
backends. Effort s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] docs/schema.md (GUIDE-schema roll-up table and an Average paragraph)

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-IGQVL93, RR-G6ZT70J, RR-PPK7LOD, RR-XZ8BL3C,
RR-DJK1RE1, RR-I1K1GZN, RR-0DNUF7E, RR-QRDMX94
