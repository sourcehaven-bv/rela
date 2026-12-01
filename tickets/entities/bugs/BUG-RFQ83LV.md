---
id: BUG-RFQ83LV
type: bug
title: Relation meta union ignores a failing when without fields
description: 'A relation grant whose when: fails and that names no meta fields leaves meta open for that role alone but lifts nothing in the union. Needs a policy decision.'
priority: medium
status: backlog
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
