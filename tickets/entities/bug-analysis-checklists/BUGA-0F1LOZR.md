---
id: BUGA-0F1LOZR
type: bug-analysis-checklist
title: 'Analysis: A request can still act as the legacy IdP webhook name'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Reproduction

- [x] A caller can be mistaken for an IdP in historical audit attribution.

## Root Cause

- [x] The request gate accepts the legacy webhook prefix.

## Fix Planning

- [x] Use one reservation check for request rejection and historical classification.
