---
id: BUGA-O4B8P38
type: bug-analysis-checklist
title: 'Analysis: rela.get_version returns nil for versions written before a type rename'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (TestSQLiteLuaHistoryAfterTypeRename fails before the fix)
- [x] Minimal reproduction steps documented (bug body: rename migration, then rela.get_version on version 1)
- [x] Environment/conditions noted (database backends with versioning; any reader)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined (design reviewed; see bug body)
- [x] Regression test planned (visibility, lua and sqlite end-to-end tests)
- [x] Related areas checked for similar issues (rela.version_by_tag shares the path and is fixed too; HTTP history keeps its own same-type check on purpose)
