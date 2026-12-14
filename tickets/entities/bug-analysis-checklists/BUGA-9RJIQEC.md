---
id: BUGA-9RJIQEC
type: bug-analysis-checklist
title: 'Analysis: Closing the services can lose the last audit records'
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
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues

**Related areas:** the sink for a failed assembly already closes before the
backend. The lease store and the realtime state write no audit records when they
stop.
