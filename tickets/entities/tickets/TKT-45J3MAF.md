---
id: TKT-45J3MAF
type: ticket
title: Changeset store on, and read routes
kind: enhancement
priority: high
effort: m
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

## Description

**Scope after the split:** this ticket turns the changeset store on and adds the
list and show routes. TKT-OBC57KU takes the decision routes (check, edit,
resolve, accept, reject, close) and TKT-GRYBHQK the push to a reviewer pile.
Requirements below that belong to those routes move with them.

Endpoints to list, show, edit an op, accept a selection and reject changesets.

- The proposer reads its own changesets. A reviewer sees an op only when they may read its target entity, or create its type for a create; other ops stay pending and are shown as a count.
- Accept checks the reviewer's ACL per op and applies through the entitymanager apply step.
- Submission pushes the changeset to a reviewer pile.

## Security requirements (sourcehaven-bv/rela#351)

- Base and proposed values in a changeset are shown to a reviewer with the same field-level `visible:` and `redact:` rules as an ordinary read of the target entity. A value the reviewer may not read is redacted in the changeset view, and an op whose values are hidden cannot be accepted or edited by that reviewer.
- A principal in proposal mode may not accept, reject or edit ops of any changeset, its own or another's. The accept, reject and edit routes refuse it with 403 naming the write mode.

## Requirements from the code review of TKT-DIQO7D9

- `ReservedIDs` is read inside store transactions by batch and linked creates.
The adapter must not wait for a second connection of the pool while the
transaction holds the write lock.
- The API has its own response type. `base_version` of a stored op never leaves
the server: it is a hash of hidden values too.

## Requirements that the design of TKT-A00VEE0 leaves to this ticket

- The accept call names, per op, a digest of what the reviewer saw, with the visible properties of a relation to remove. It is compared after `ClaimOps`.
- The route holds a claim while it applies. Recording the results fails when the claim token no longer matches.
- The results are recorded in the transaction of the apply, on its connection.
- A reject is audited, without content. It is refused for a principal in proposal mode, and without a changeset id or proposer.
- The review warns when an op starts a scripted automation, or one with elevated rights.
- `PreviewDelete` tells whether a delete is possible. The route limits its rate and writes a `denied-write` record when it is refused.
- A `ClearsError` is shown to the reviewer as the relations that also go. The accept call sends the ones the reviewer agrees to in `Clears`.
- `WithReservedIDs` in `internal/appbuild/export_test.go` goes when the services set `ReservedIDs` themselves.

Accepting must not ship before a release with TKT-OS513VI: in a rolling deploy
an older binary keeps an old proposer on a row that it edits directly.

## Requirements that the design of TKT-VZWBK1G leaves to this ticket

- Turn the store on with one `appbuild.WithProposals` value per project. A server with several tenants needs one per tenant, and a Configure save must reuse it (`pkg/relaserver/configure_fs.go`).
- Judge the need for a DPIA and the place of changesets in the export again.
- Do not turn the store on before TKT-7RBD1HO is done: a proposer can still infer that a hidden entity was deleted.
- A reviewer can close a changeset. The right to do so is checked on the changeset, not on its targets. It rejects every undecided op, and answers the same for a hidden and an erased op.
- A relation in a changeset is judged by the same rules as a live one, both when it is proposed and when it is applied (TKT-ZNS7V8). `checkRelationCreate` and `checkRelationRemove` of the entity manager answer, with the planned row when the changeset also writes the source. The `edges` gate of `NewChangesets` then goes. A test compares a live write and a proposal per rule. This belongs in the pull request that first has both changes.
- An apply that finds its target deleted does not mark the op stale in a way that the proposer sees. It stays undecided, as with a hidden target.
