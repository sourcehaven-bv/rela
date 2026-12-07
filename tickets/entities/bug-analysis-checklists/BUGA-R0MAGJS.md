---
id: BUGA-R0MAGJS
type: bug-analysis-checklist
title: 'Analysis: Global face-scoped read grant hides faces a conferred role grants'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (TestReadQuery_GlobalFaceGrantKeepsConferredFaces)
- [x] Minimal reproduction steps documented (bug description)
- [x] Environment/conditions noted (faced type; global grant on fewer faces than a conferred grant; every backend)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined (keep the shortcut only when conferred roles add no face; otherwise a query with a face-only branch for the global faces plus one branch per conferring relation)
- [x] Regression test planned (unit repro in internal/acl plus the randomized reference-model test in internal/affordances)
- [x] Related areas checked for similar issues (ReadableFacesMany, visibility and httpapi consumers take ReadQuery; GateTraversal and directOnly refuse or pass the new shape as before)
