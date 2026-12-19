---
id: TKT-1D3WNR8
type: ticket
title: Stale proposals and conflict resolution
kind: enhancement
priority: medium
effort: l
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

- Per property at accept: live equal to base applies, live equal to proposed is a no-op, anything else is a conflict the reviewer resolves (keep live, take proposed, edit).
- Body hunks relocate like comment suggestions and go stale when they cannot.
- A delete of a target shows to nobody who cannot read it (TKT-7RBD1HO); a rename is followed.
- The changeset page flags staleness when the base moves (change feed).
- Changesets expire after a configurable age.

## Split off

TKT-K5NDTA8 connects deletes, purges and renames to the changeset store.
