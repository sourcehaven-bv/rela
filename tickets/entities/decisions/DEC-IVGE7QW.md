---
id: DEC-IVGE7QW
type: decision
title: Automated writers propose changesets outside the graph
context: AI scripts and MCP clients write straight to the live graph today. An AI writer can hallucinate or follow injected instructions, and nothing records that an AI proposed a change. LLM action proposals are not stored, and comment suggestions cover body text only.
consequences: Automated writers in proposal mode cannot write live. Unreviewed content stays out of the graph, search, views and automations. Accepting runs the full write path as the reviewer, with the proposer recorded in audit and version history. Proposed entities do not show in lists or views until accepted; the review screen renders them itself.
date: "2026-12-12"
status: accepted
---

## Decision

Automated writers can be put in **proposal mode**. Their writes become
operations in a **changeset** stored outside the graph, like comments, piles and
leases, with fs-KV, sqlite and postgres backends. A person reviews the changeset
and accepts or rejects it per operation, per entity or in one go.

- **Operations:** create (with an id allocated at propose time), patch (per
property, with its base value; body as text hunks), delete, relate and unrelate.
Rename, attachments and file properties are out of scope for now.
- **Propose time:** the proposer's own ACL, client ceiling and validation are
checked. No automation, audit or store write runs. A proposer can only propose
what it could write itself.
- **Accept:** the reviewer's ACL is checked per operation, and the full write
path runs as the reviewer, automations included. On postgres the accepted
selection is one transaction. The reviewer may edit a proposed value before
accepting.
- **Conflicts:** per property, a live value equal to the base applies, one
equal to the proposed value is a no-op, and anything else is a conflict the
reviewer resolves. Never a silent overwrite.
- **Mode:** compiled from policy at load. A client baseline can set
`writes: propose`. Scheduled scripts that declare the `ai` capability propose by
default; plain scheduled scripts and stdio MCP write live. A client in proposal
mode cannot choose to write live.
- **Provenance:** a new `store.Origin` kind records the changeset and the
proposer in version history; `audit.Record` gains `ProposedBy`.

## Alternatives rejected

- **A draft face per entity.** Faces are declared per type by the operator,
give each entity one draft slot, cannot express a delete, and keep the draft in
the graph where search, automations and other AI clients reach it.
- **A branch-like world.** Every read path on four backends would have to
honour an overlay, plus merge semantics. Too large for the benefit now; a
read-only preview of one changeset can be added later.

The full analysis is in RES-AYRDB5E.
