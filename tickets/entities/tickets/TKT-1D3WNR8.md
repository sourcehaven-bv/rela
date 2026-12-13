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
- A deleted target makes its ops stale; a rename is followed.
- The changeset page flags staleness when the base moves (change feed).
- Changesets expire after a configurable age.

## Data lifecycle (sourcehaven-bv/rela#407)

- A delete calls `MarkStale`: the copied content stays until the changeset expires.
- A history purge of an entity and an erasure call `PurgeEntity`, which removes the copied content at once.
- An erasure of a principal calls `PurgeProposer`.
- The purge and erasure hooks must ship before TKT-45J3MAF turns the changeset store on, because proposals copy entity content.
- A proposer identity is a hash, so an erasure must find the changesets of a person by the stored user name.
