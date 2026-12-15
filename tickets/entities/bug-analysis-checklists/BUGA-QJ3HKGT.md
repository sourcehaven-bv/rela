---
id: BUGA-QJ3HKGT
type: bug-analysis-checklist
title: 'Analysis: The index search can leave out readable rows'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (the test of AM-search-admits-every-hit fails with the cap)
- [x] Minimal reproduction steps documented (in the test)
- [x] Environment/conditions noted (projects in files, which use the search index)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined (see the bug)
- [x] Regression test planned (AM-search-admits-every-hit)
- [x] Related areas checked for similar issues (the PostgreSQL search reads in pages and has no cap)
