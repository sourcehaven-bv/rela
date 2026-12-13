---
id: BUGA-HV4J3L4
type: bug-analysis-checklist
title: 'Analysis: A read in the past judges a relation branch by a reused entity id'
started: "2026-12-13"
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

**Reproduction:** `ACLGateTellsAReusedIDApart` in `internal/store/storetest/instant.go`.
Create an entity, take an instant, delete the entity, create another with the
same id and relate a user to it. A gated read at the instant returned the old
row. All four cases fail without the fix.

**Approach:** under a read instant, a gate that reads today's relations also
requires that the candidate's entity still holds its id: at least one face it
had then was not deleted since. Deleting and making again one face of an entity
that stayed does not close its past. Ordinary reads are not changed.

**Threat:** a reader of the new entity sees content or existence of the old one.
The check fails closed. It relies on the delete version, as history does.

**Related areas:** branch properties have the check since TKT-FUW942A. The gate on
the endpoint of a `related(...)` traversal had the same fault and is fixed here.
A rename never frees an id. Soft delete keeps the id.
