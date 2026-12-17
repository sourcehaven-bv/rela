---
id: TKT-QU9PARY
type: ticket
title: Answer a refused CalDAV move so the client does not drop the to-do
kind: enhancement
priority: medium
effort: s
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

## Description

A CalDAV client moves a to-do with a PUT into the new collection and then a
DELETE from the old one. When the role holds no `create` grant on the membership
relation, the PUT answers success with the stored to-do. The client then sends
the DELETE. If the role may remove the membership, the to-do ends up in no
collection, and `on_delete` can run.

TKT-ZNS7V8 answers 403 when a `relations:` rule refuses the PUT. Decide whether
a refusal by the ACL or by a cardinality bound gets the same answer.
