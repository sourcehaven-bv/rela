---
id: TKT-U4IQO0A
type: ticket
title: Hold the postgres audit chain lock only at the end of a write transaction
kind: enhancement
priority: medium
effort: s
status: backlog
---

## Description

The postgres audit hash chain takes a per-schema advisory lock (`pgaudit`
`lockChain`) when a record is appended inside the write's transaction and holds
it until commit. Take the lock, read the chain head and append as the last
statements before commit, so the chain lock is held for one append plus the
commit instead of the whole Tx.

## Why

Needed for concurrent write transactions (serializable isolation). Without it,
audited writes in a tenant stay serialized for their whole duration.

## Done when

- Records of one Tx are buffered and appended at the end of the Tx, still
inside it, so a rollback leaves no record.
- `rela audit verify` passes under concurrent writers on postgres.
- sqlite behaviour unchanged.
