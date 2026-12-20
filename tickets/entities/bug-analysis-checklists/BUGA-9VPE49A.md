---
id: BUGA-9VPE49A
type: bug-analysis-checklist
title: 'Analysis: Conflict resolution ignores the fields: write policy'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Reproduction

- [x] The conflict parser loses the source face on a state-scoped relation.

## Root Cause

- [x] docToRelation ignores the path.

## Fix Planning

- [x] Assert the source face on both sides and after resolving and check HTTP denial text.
