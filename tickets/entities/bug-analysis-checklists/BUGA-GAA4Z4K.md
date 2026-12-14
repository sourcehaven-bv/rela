---
id: BUGA-GAA4Z4K
type: bug-analysis-checklist
title: 'Analysis: Copy guard skips a rule whose when: fails'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Reproduction

- [x] Bug reproduced locally: `TestCopyChecks_FailingSelectorRefuses` returned 200 before the fix
- [x] Minimal reproduction steps documented: in the bug description
- [x] Environment/conditions noted: any backend; needs a guard rule whose `when_condition:` can fail on a stored value

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined: report the failure as a load error, as a `relations:` failure already is; keep `predicate.ErrNilOperand` as "does not apply"
- [x] Regression test planned: one at the engine, one through the HTTP copy
- [x] Related areas checked for similar issues: `internal/writerule` already refuses a write on a selector error; `then:` errors are violations
