---
id: BUGA-0Z6JXVM
type: bug-analysis-checklist
title: 'Analysis: Edit form can open a content-free list row and save its body unguarded'
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally
- [x] Minimal reproduction steps documented
- [x] Environment/conditions noted

**Steps:** `fetchList('ticket')`, then `fetchEntity('ticket', id)` within 60
seconds returns the cached row without a body or content token
(`entities.test.ts`, "does not let fetchEntity serve a listed row").

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues

**Approach:** stop filing list rows in the per-entity cache. No caller reads a
row from that cache except `fetchEntity`, and it needs a full entity.
