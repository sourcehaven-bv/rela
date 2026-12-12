---
id: TKT-DIQO7D9
type: ticket
title: Plan and apply changesets in entitymanager
kind: enhancement
priority: high
effort: l
status: backlog
---

## Description

- **Plan step:** run a write as the proposer without committing: ACL and client ceiling, field gate, structural and custom validation, transition rules. No automations, audit or store write. Returns the warnings stored on the op.
- **Apply:** apply a selection of mixed ops (create, patch, delete, relate, unrelate) as the reviewer in one store transaction, generalising `CreateBatch`. Ops may reference ids created earlier in the selection. Automations run as for ordinary writes. Errors are reported per op.
- **Provenance:** a `store.Origin` kind for proposals carrying changeset id and proposer, into version rows; `ProposedBy` on `audit.Record`. Rejects are audited without content.

See DEC-IVGE7QW.
