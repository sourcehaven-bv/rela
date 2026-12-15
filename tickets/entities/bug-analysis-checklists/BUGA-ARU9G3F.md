---
id: BUGA-ARU9G3F
type: bug-analysis-checklist
title: 'Analysis: Property triggers fire on a decimal list whose values did not change'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (three new cases in TestPropertyTrigger_NonStringValues fail without the fix)
- [x] Minimal reproduction steps documented (bug body)
- [x] Environment/conditions noted (any backend; the comparison is in the trigger engine)

## Root Cause

- [x] Immediate cause identified (why1) (why1)
- [x] Contributing factors found (why2-3) (why2-3)
- [x] Systemic cause explored (why4-5) (why4-5)

## Fix Planning

- [x] Fix approach determined (compare decimal lists element by element)
- [x] Regression test planned (cases in TestPropertyTrigger_NonStringValues)
- [x] Related areas checked for similar issues (a decimal inside a rows property also compares as text; the guide now says so and a test pins it. from: and becomes: keep their list behaviour)
