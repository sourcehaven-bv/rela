---
id: TKT-K5NDTA8
type: ticket
title: Proposals follow deletes, purges and renames
kind: enhancement
priority: high
effort: m
started: "2026-12-14"
completed: "2026-12-15"
status: done
---

## Description

A proposal copies content of the entity that it changes. When that entity is
deleted for good, purged, renamed or moved to another content state, the copy
must follow. `EraseEntity`, `RenameEntity` and `PurgeProposer` exist in the
changeset store, but nothing calls them. Production has no changeset store yet.
This must ship before TKT-45J3MAF turns it on.

## Requirements

- A hard delete, the purge of a soft-deleted entity and a history purge erase the copied content and the id. A soft delete erases nothing, because it can be undone.
- A rename and a move to another content state are followed, also by migrations.
- The cleanup survives a crash right after the delete, and an append or an apply that ends later.
- Proposals on an entity that still exists are never erased by mistake, for example after a rename. A history purge is the one exception.
- The delete of one content state erases only what is about that state.
- A command erases everything that one user proposed.
- An erasure leaves an audit record: which entity, how many changesets, and by whom, without values.
