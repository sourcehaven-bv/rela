---
id: BUGA-E8FPW7H
type: bug-analysis-checklist
title: 'Analysis: A roll-up condition over the relation depth cap is cut off silently'
started: "2026-12-23"
completed: "2026-12-24"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally
- [x] Minimal reproduction steps documented
- [x] Environment/conditions noted

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues

**Notes**

- The new conformance cases failed on SQLite before the fix: a roll-up with a
condition six relations deep returned an answer and no error.
- Conditions: any roll-up on Postgres or SQLite with a nested condition over
`store.MaxRelationDepth` in `Require`, `PickRequire`, or `Counts`.
- Related areas checked: the gates of flat, along and siblings roll-ups, and
the roll-up leaf in a Where tree on Postgres. The leaf had the same gap.
