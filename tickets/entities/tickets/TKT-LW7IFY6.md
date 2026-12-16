---
id: TKT-LW7IFY6
type: ticket
title: Judge a relation write again when a source face appears before its transaction
kind: enhancement
priority: medium
status: backlog
---

## Description

A relation write is judged by the `relations:` rules on the source rows it can
see. A face of the source that another writer stores between that judgment and
the write's transaction is not judged. This holds for a live `CreateRelation`
and `DeleteRelation`, and for a changeset apply (TKT-A00VEE0), which compares
only the versions of the rows it judged.

## Requirements

- Inside the write's transaction, the set of judged source faces is the set the transaction sees. A face added since makes the write judge again, or the write is refused.
- Live writes and the changeset apply follow the same rule.
- A test stores a new face between the judgment and the transaction, for a live write and for an apply.
