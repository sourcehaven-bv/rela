---
id: BUGA-3E5RUN1
type: bug-analysis-checklist
title: 'Analysis: Renumber after an explicit order write rewrites other sources'' edges unchecked on the data-entry path'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (relation_renumber_acl_test.go: an explicit _order_in PATCH that collapses a gap renumbered another source's edge although the caller could not update that source)
- [x] Minimal reproduction steps documented (two incoming edges into one target from sources with different grants; PATCH one edge's _order_in onto the other's value)
- [x] Environment/conditions noted (any backend; data-entry handle, which is not field-gated)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined (the renumber after an explicit write runs the move's checks per affected source, on both handles, and refuses with 403)
- [x] Regression test planned (entitymanager renumber_gate_test.go and httpapi relation_renumber_acl_test.go)
- [x] Related areas checked for similar issues (the bulk relations PATCH path writes _order_in too and is covered)
