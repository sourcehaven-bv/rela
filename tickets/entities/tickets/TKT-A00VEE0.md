---
id: TKT-A00VEE0
type: ticket
title: Apply accepted changeset ops in one transaction
kind: enhancement
priority: high
effort: l
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

Apply a selection of mixed ops (create, patch, delete, relate, unrelate) as the
reviewer, in one store transaction. Automations run as for ordinary writes.
Errors are reported per op. TKT-DIQO7D9 delivers the op type and Plan.

## Requirements from the design review of TKT-DIQO7D9

1. The accept call names, per op, a digest of what the reviewer saw. It is compared after `ClaimOps`. Audit records who edited an op.
2. Refused for a principal in proposal mode, and without a changeset id or proposer. The same holds for the reject record.
3. Authorization, gates and the base compare run for all ops before any save hook runs.
4. An op that depends on a proposed create runs only when that create is selected or was accepted in this changeset. A stored row with the same id does not count, and the stored type must match.
5. Relation rules, capacity, scopes, ownership and transition preconditions judge the state after the whole selection, inside the transaction. Edges of selected deletes count as leaving. Each updated row keeps its own flow preparation.
6. The op results can be recorded in the same transaction, so a crash leaves no half state. Follow-ups run after the commit and survive a disconnect.
7. An existing edge is always reported as existing, without a comparison that could reveal a hidden value. The creatable and removable gates of the data-entry API apply.
8. A delete is soft where the type supports it. Taking relations and owned entities along needs the reviewer's opt-in, with a digest of that set; a changed set is a conflict.
9. A retry happens only when a row changed between prepare and commit. A delete whose base version differs is a conflict.
10. Provenance: a `store.Origin` kind with changeset and proposer, also kept when a trigger writes the row; `ProposedBy` with identity, user and tool on `audit.Record`, also in automation jobs. Rejects are audited without content.

See DEC-IVGE7QW.

## Requirements from the code review of TKT-DIQO7D9

Plan leaves these to the apply: `enforce: write` rules, refusals by before-save
hooks, strict validation, and channel delete guards. An op on an entity that a
selected delete takes along fails.

TKT-45J3MAF takes the digest, the claim and the audit of rejects. TKT-OS513VI
takes the provenance.

The follow-up of an accepted change captures the version at once, as a version
tag does. Otherwise a direct edit inside the quiet window would leave history
without the proposer.
