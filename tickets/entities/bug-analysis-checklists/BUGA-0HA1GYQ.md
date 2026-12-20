---
id: BUGA-0HA1GYQ
type: bug-analysis-checklist
title: 'Analysis: Relation grants from roles that cannot write the edge widen the verdict'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Reproduction

- [x] A role unable to write a relation can widen another role's grant.

## Root Cause

- [x] Listed grants count independently of the source verb.

## Fix Planning

- [x] Use the same global and source verb checks for both paths.
