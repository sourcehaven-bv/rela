---
id: BUGA-M1JYCZA
type: bug-analysis-checklist
title: 'Analysis: Relation write grants narrow when a role with a relations: block is added'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (TestRelationUnion_* fail on develop: per-operation, face, ceiling and monotonicity cases)
- [x] Minimal reproduction steps documented (TestRelationUnion_PerOperation: restrictor plus maker loses create on cites)
- [x] Environment/conditions noted (any backend; affordance resolver only, memstore in tests)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined (relationLifts: global roles that list no grant lift create, remove and meta by their verb on the source; threat model and design review in BUG-826XOX)
- [x] Regression test planned (per-operation table, face test, ceiling test, property test over every role subset)
- [x] Related areas checked for similar issues (failing when: without fields filed as BUG-RFQ83LV; relation_grants holders as BUG-AW2HFB5)
