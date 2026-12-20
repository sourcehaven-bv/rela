---
id: BUG-RFQ83LV
type: bug
title: Relation meta union ignores a failing when without fields
description: A failed relation condition leaves metadata writable in isolation.
priority: medium
why1: No fields list means no opt-in.
why2: Only explicit fields closed metadata.
why3: The union considered an absent list only for passing grants.
why4: This differed from the default for one role.
why5: A failing predicate had no consistent effect on open metadata.
prevention: Require a passing condition to open metadata and preserve independent grants.
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Open decision

A relation grant whose `when:` fails and that names no meta `fields:` leaves
every meta key writable for that role held alone, yet lifts nothing beside a
role that closes meta. Either the failing `when:` should close meta for the role
alone (narrows single-role behaviour), or it should lift meta in the union
(widens). Pinned by `TestRelationUnion_PerOperation` (donemeta rows).

BUG-826XOX settled the second case first raised here: a role conferred on the
row no longer lifts meta, because the relation write gate counts global roles
only.
