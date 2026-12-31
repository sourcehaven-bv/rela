---
id: BUGA-H985ZL7
type: bug-analysis-checklist
title: 'Analysis: dataentry catch-all 422s send raw backend error text'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (TestHandlers_StoreWriteFaultIs500: a store whose writes fail with SQLSTATE text answered 422 with that text before the fix)
- [x] Minimal reproduction steps documented (a backend fault during a PATCH, create or relation create)
- [x] Environment/conditions noted (any backend; most visible on postgres, whose errors name schema, table and SQLSTATE)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined (allowlist typed refusals as 422; everything else to writeInternalError)
- [x] Regression test planned (TestNoErrorTextOutsideClientErrors and write_fault_test.go)
- [x] Related areas checked for similar issues (relation history restore and comment-suggestion accept had the same leak and are fixed)
