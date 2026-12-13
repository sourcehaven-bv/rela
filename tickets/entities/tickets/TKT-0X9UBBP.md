---
id: TKT-0X9UBBP
type: ticket
title: Changeset store for proposals
kind: enhancement
priority: high
effort: m
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

Add a `proposals` subsystem outside the graph, built like comments, piles and
leases (DEC-IVGE7QW).

- `Changeset{ID, Proposer, Source, Model, Note, Status, Created, Ops}`; status is open, submitted, accepted, rejected, partial or expired.
- Op kinds: create (type, face, pre-allocated id, properties, body), patch (set and unset per property with its base value; body as text hunks), delete (base version), relate and unrelate (relation properties).
- Store interface with fs-KV, sqlite and postgres (tenant schema) backends, a conformance suite every backend passes, and caps per changeset and per proposer.
- Lifecycle hooks for entity rename and delete, as piles have.
- Changesets hold copies of entity data in a side store. Include them in the tenant export and tenant deletion, drop the ops of an entity on its deletion and on a history purge, and give them a retention period (expired changesets are removed, not only marked).
