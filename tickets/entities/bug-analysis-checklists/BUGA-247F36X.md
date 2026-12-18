---
id: BUGA-247F36X
type: bug-analysis-checklist
title: 'Analysis: A document render is shared between clients of one user with different ceilings'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally: two concurrent renders of one document by one user shared the first result
- [x] Minimal reproduction steps documented
- [x] Environment/conditions noted: needs `client_baselines` or `scope_grants`

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined: `renderKey` adds client type, scopes and write mode
- [x] Regression test planned: `TestRenderKey`, `TestRender_ConcurrentWriteModes`
- [x] Related areas checked for similar issues: the only other shared call hashes attachment files and depends on no caller
