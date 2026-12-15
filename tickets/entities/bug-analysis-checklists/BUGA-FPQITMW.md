---
id: BUGA-FPQITMW
type: bug-analysis-checklist
title: 'Analysis: A filter or sort can use a field that a conferred role hides'
started: "2026-12-13"
completed: "2026-12-13"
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
- [x] ~~Systemic cause explored (why4-5)~~ (N/A: why3 names it)

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues

## Notes

`TestFieldVisibleOnEveryRow_ConferredRoleHides` fails on the code before
TKT-3X3P163. A role of the user's own grants must confer the other faces, and
hide a property there. The other callers of global roles in `fieldfilter.go` and
`searchscope.go` were checked and follow the read gate.
