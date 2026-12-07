---
id: BUGA-AVLGPC8
type: bug-analysis-checklist
title: 'Analysis: Property triggers never fire on non-string values'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (TestPatch_IntegerPropertyFiresTrigger and TestPropertyTrigger_NonStringValues fail without the fix)
- [x] Minimal reproduction steps documented (bug body)
- [x] Environment/conditions noted (26.12.0, SQLite build; any backend)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined (JSON-equal comparison as in flowengine.ChangedProps)
- [x] Regression test planned (engine table test and HTTP PATCH test)
- [x] Related areas checked for similar issues (template interpolation of {{new.x}} also reads GetString; noted as a follow-up)
