---
id: BUGA-54G20RX
type: bug-analysis-checklist
title: 'Analysis: Incoming relation PATCH/DELETE judge meta on the path entity'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (TestV1IncomingRelationWrite_JudgesMetaOnSource: a resolver that hides `secret` on the source row only; the incoming PATCH served it before the fix)
- [x] Minimal reproduction steps documented (POST an incoming edge with meta hidden on its source, then PATCH it with direction=incoming from the target)
- [x] Environment/conditions noted (any backend; relation meta grants that differ between the two endpoint rows)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined (relationMetaSource and edgeSourceRow pick the source row as GET does; relationView judges the view and the ETag on it)
- [x] Regression test planned (incoming PATCH and DELETE with the source's ETag)
- [x] Related areas checked for similar issues (incoming create already judged on the source and now serves the same ETag)
