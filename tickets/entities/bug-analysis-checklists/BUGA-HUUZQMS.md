---
id: BUGA-HUUZQMS
type: bug-analysis-checklist
title: 'Analysis: List row tokens resolve field verdicts per row'
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally
- [x] Minimal reproduction steps documented
- [x] Environment/conditions noted

**Result:** not reproduced.
`TestQueryBudget_ListPageACLRelatedWhenIsSizeIndependent` lists 10 and 50 rows
under a `related(...)` `visible:` grant and counts one `MatchingFaces` call at
both sizes, with `hiddenProperties` in the row loop.

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues

**Approach:** no code change. The budget test now also asserts that a row omits
the token of a hidden field, so the token path is held to the per-page cost.
