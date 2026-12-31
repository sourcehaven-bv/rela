---
id: BUGA-1JC3DKA
type: bug-analysis-checklist
title: 'Analysis: GraphCount total under a world with Any differs between naive and pgstore'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Reproduction
- [x] Query a world with three page IDs and a branch selecting only published faces. The page with only a default face drops out of both counts on the file backend.

## Root Cause
- [x] Count uses the branch-filtered candidate length for total. The store contract and SQL count all IDs admitted by the world and top-level face restriction.

## Fix Planning
- [x] Count the unfiltered world independently in this path only. Preserve branch-before-ranking semantics and gated counts. Add shared world assertions and enable differential total comparisons.
