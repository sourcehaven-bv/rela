---
id: BUGA-1S2AMH3
type: bug-analysis-checklist
title: 'Analysis: Relation meta union ignores a failing when without fields'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Reproduction

- [x] A failed relation condition leaves metadata writable in isolation.

## Root Cause

- [x] No fields list means no opt-in.

## Fix Planning

- [x] Require a passing condition to open metadata and preserve independent grants.
