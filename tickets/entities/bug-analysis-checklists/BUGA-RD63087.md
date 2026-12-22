---
id: BUGA-RD63087
type: bug-analysis-checklist
title: 'Analysis: Invalid text in a property answers 500 instead of 422'
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (a title with a NUL: 500 on create and PATCH)
- [x] Minimal reproduction steps documented
- [x] Environment/conditions noted (every backend; a unique property only on Postgres)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues (relation meta, unique check, flows, remote sync)
