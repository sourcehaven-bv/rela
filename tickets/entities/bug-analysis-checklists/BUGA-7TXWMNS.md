---
id: BUGA-7TXWMNS
type: bug-analysis-checklist
title: 'Analysis: Unguarded copies write mapped fields without the field write check'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (TestCopy_MappedFieldsPassTheFieldGate answered 200 and created the memo without the fix)
- [x] Minimal reproduction steps documented (alice may write only `title` on memo; POST /api/v1/_copies/memo-owner maps `owner` too)
- [x] Environment/conditions noted (any backend; an unguarded copy with a mapping onto a field outside the caller's `fields:` grant)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined (judge the changed properties through the field gate in buildCopyTarget; give the HTTP copy surface the field-gated handle)
- [x] Regression test planned (entitymanager and httpapi tests)
- [x] Related areas checked for similar issues (conversions already use FieldGated; no other caller runs CopyState)
