---
id: TKT-OS513VI
type: ticket
title: Record the proposer in audit and version history
kind: enhancement
priority: high
effort: m
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

Record who proposed a change when a reviewer accepts it (DEC-IVGE7QW).

- Version history of entities and relations names the changeset and the proposer, next to `store.Origin`.
- `audit.Record` gets `ProposedBy`, with the identity, user and tool of the proposer, and who edited the op.
- Both are read from the ctx, so a write by an automation or trigger of the accepted change carries them too.
- A background job carries the changeset and proposer in its payload. The queue carries no ctx values.
- Every audit sink and every store backend with version history keeps the new fields. History read-out gates the proposer as it gates other people.

TKT-A00VEE0 sets the values when it applies a changeset.
