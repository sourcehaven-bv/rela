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
row.

**Approach:** under a read instant, a gate that reads today's relations also
requires a live row of the same id and type that is older than the instant
(`created_at`). A branch on properties uses the same test on its own row. The
first version of the fix searched the history for a delete. That failed open
when the delete had no version, and after a rename that only changed the case
of the id. The age of the live row needs neither. SQLite gains the column;
postgres had it. Ordinary reads are not changed.

**Threat:** a reader of the new entity sees content or existence of the old one.
The check fails closed: an unknown age, or an entity whose rows were all made
again, hides the past from a reader who depends on a relation.

**Related areas:** branch properties use the same test now. The gate on the
endpoint of a `related(...)` traversal had the same fault and is fixed here.
Rename and soft delete keep the age of a row.
