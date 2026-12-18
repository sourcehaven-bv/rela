---
id: TKT-1D3WNR8
type: ticket
title: Stale proposals and conflict resolution
kind: enhancement
priority: medium
effort: m
status: backlog
---

## Description

- Per property at accept: live equal to base applies, live equal to proposed is a no-op, anything else is a conflict the reviewer resolves (keep live, take proposed, edit).
- Body hunks relocate like comment suggestions and go stale when they cannot.
- A delete of a target shows to nobody who cannot read it (TKT-7RBD1HO); a rename is followed.
- The changeset page flags staleness when the base moves (change feed).
- Changesets expire after a configurable age.

## Data lifecycle (sourcehaven-bv/rela#407)

- A hard delete, a history purge and an erasure of an entity call `EraseEntity`, which removes the copied content and the id. A soft delete does not.
- An erasure of a principal calls `PurgeProposer`.
- The purge and erasure hooks must ship before TKT-45J3MAF turns the changeset store on, because proposals copy entity content.
- `PurgeProposer` takes the key of a user (`proposer.UserKeyOf`), not the proposer identity.

## Requirements that the design of TKT-7RBD1HO leaves to this ticket

- A hard delete of a whole entity and a purge call `EraseEntity` through an idempotent job that is retried. It is queued in the transaction of the delete, and runs again after the longest append, so a concurrent append cannot keep a copy. It also runs after a claim that was live at the delete has completed, because an op that is being applied can still become an accepted one with its content.
- A soft delete erases nothing, because it can be undone. The purge of a soft-deleted entity does.
- The design decides what the delete of one content state of several does.
- An erasure leaves an audit record: which entity, how many changesets, and by whom, without values.
