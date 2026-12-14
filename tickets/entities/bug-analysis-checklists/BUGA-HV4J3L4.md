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

**Approach:** every row keeps the time since which it has held its id
(`entities.id_since`). An insert and a rename set it; an update and an undone
delete keep it. Under a read instant, a gate that reads today's relations
requires a live row of the same id and type that has held the id since before
the served row was written. A branch on properties uses the same test on its
own row. Ordinary reads are not changed.

**Rejected:** searching the history for a delete (a delete can lack a version),
and the insert time of the live row (a rename onto the id keeps it, and the
read instant can lie between the two entities).

**Threat:** a reader of the new entity sees content or existence of the old one.
Ways to reuse an id: create after delete, rename onto a deleted id (also as
part of a type conversion), and a rename that only changes the case. The check
fails closed: an unknown time hides the past from a reader who depends on a
relation. So does a type change, a restore from history, and on SQLite the past
before the last write or rename that came before the upgrade.

**Upgrade:** rows get the latest time the database still knows, also
soft-deleted ones. Postgres takes the insert time, SQLite the last write, because
it recorded no insert time. A later rename onto the id counts on both. It is
found by its `rename` version or by the id it retired (`retired_ids`). Before the
fix SQLite did not change `updated_at` on a rename, so there the last write alone
is too early for a renamed row.

**Remaining after the upgrade:** a rename that left neither record still gives a
time that is too early. Its version was not stored, and it either changed only
the case of the id or came before `retired_ids` existed. A reader of the renamed
entity can then still read the past of an older entity with that id. The next
write does not repair this. It is accepted: it needs a reused id, a missed
version and one of those two kinds of rename.

**Remaining:** postgres dates a write by the start of its transaction, so a write
that reuses an id can be dated slightly too early when other writes to that id
finish while its transaction waits. The window is the wait itself and needs
write access to both. It is accepted.

**Severity:** CVSS 3.1 AV:N/AC:H/PR:L/UI:N/S:U/C:L/I:N/A:N, 3.1 (low).

**Related areas:** the gate on the endpoint of a `related(...)` traversal had the
same fault and is fixed here.
