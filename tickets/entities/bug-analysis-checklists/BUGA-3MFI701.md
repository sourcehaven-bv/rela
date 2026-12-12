---
id: BUGA-3MFI701
type: bug-analysis-checklist
title: 'Analysis: Cardinality finding names an inverse id without its relation'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally
- [x] Minimal reproduction steps documented
- [x] Environment/conditions noted

A relation `addresses` (decision -> requirement) with `min_incoming: 1` and
`inverse: {id: addressed-by}` reports `REQ-002 must have at least 1
'addressed-by' relation(s), has 0`; the MCP payload has `relation:
addressed-by`. `TestHandleAnalyzeCardinality_IncomingUsesInverseLabel` pinned
exactly this. Any backend.

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues

Fix: `CardinalityViolation.RelationType` is always the declaring relation; a new
`Inverse` field carries the inverse id on an incoming bound, and `Message()`
renders `'part-of' (inverse of 'contains')`. MCP adds `inverse`. CLI and the
analyze page render through `Message()`. Tests: a `Message()` table test and the
updated MCP test. Related: no other surface reads `RelationType`.
