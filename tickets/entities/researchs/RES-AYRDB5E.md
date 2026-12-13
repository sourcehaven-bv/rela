---
id: RES-AYRDB5E
type: research
title: Proposal mode for automated writers
summary: Changeset store outside the graph; automated writers propose and a person accepts under their own name
status: done
---

## Problem

An automated writer (a scheduled AI script, an MCP client) writes to a draft,
not to the live graph. A person reviews the draft and accepts or rejects it, per
change, per entity or in one go. An accepted change becomes live under the
reviewer's name. History records which principal proposed it. This is the main
defence against hallucination and prompt injection by AI writers.

## Context

- **`llm:` action proposals** (`internal/actionproposal`). Shape: `Set[{Property,
Current, Proposed}]`, `Relate`, `Create`. Not stored: the proposal lives in the
HTTP response and a Vue `ref`. Accept replays ordinary writes as the reviewer,
with a per-property stale check against `Current`. Nothing records that an AI
proposed it.
- **Comment suggestions** (`internal/comments`). Stored outside the graph (file,
sqlite, pg backends). Text anchor plus replacement, accept through `PatchEntity`
with `ExpectedVersion`, 409 `suggestion_stale`, conditional resolve as the
claim. Body text only.
- **TKT-H3ILCP** (backlog): track changes for the body, with a change-set id and
Accept all / Reject all per change set.
- **Faces, worlds, copies** (DEC-NPZICR). Per-type, schema-declared content states;
a guarded `copies:` definition moves a face, runs the target face's triggers and
stamps `store.Origin{Copy}` into version history.
- **Write path.** No single choke point in `entitymanager`; each entry point does
ACL and attribution. `CreateBatch` is atomic but create-only. Dry-run exists
only for create (`ValidateCreate`), rename and convert.
- **Attribution.** `audit.Record` has `Principal`, `TriggeredBy`, `AssertedBy`, `By`.
`store.Origin` has one kind, `OriginCopy`, carried into version rows. There is
no "proposed by" field.
- **Principals.** AI is not marked on the principal: a Lua script calling `ai.chat`
writes as `ToolScheduler`. Client ceilings (`client_baselines`, by JWT
`principal_type`) are compiled at load. Stdio MCP has no claims and no ceiling.

## Options

### A. A draft face per entity

Every proposable type declares a `proposal` face; writers write that face;
accept is a guarded copy into the live face.

- Pro: reuses copies, face ACL, per-face history, and worlds can show "as if
accepted".
- Con: faces are operator-declared per type, and adding faces to a live type is a
data migration that changes every write grant. Most types are faceless, and
users and groups must stay faceless.
- Con: one slot per entity. Two proposers, or two runs of one script, overwrite each
other.
- Con: a face cannot express a delete, and identity-scoped relations (the default)
are shared by all faces, so they cannot be drafted.
- Con: the draft is in the graph: searchable, readable by other AI clients, and
subject to automations. Injected text spreads before review.

Verdict: wrong tool. Faces model content states the operator designs, not a
review queue for arbitrary writers.

### B. A changeset store outside the graph (recommended)

A new `proposals` subsystem, built like comments, piles and leases: its own
store interface with fs-KV, sqlite and pg (tenant schema) backends and a
conformance suite. A changeset is an ordered list of operations plus provenance.
Accept applies the selected operations through `entitymanager` as the reviewer.

- Pro: works for every type with no schema change.
- Pro: any number of concurrent proposals; creates, deletes, relations and property
edits are all plain operations.
- Pro: nothing unreviewed enters the graph, the search index, views, rollups or
other AI clients' context. This is the strongest injection boundary.
- Pro: generalises the stored-nowhere `actionproposal` shape, and matches how
comment suggestions already live.
- Con: a proposed entity is not in the graph, so lists, views and search do not show
it. The review screen renders proposals itself.
- Con: validation runs twice (at propose time for feedback, at accept for real), and
accept needs an atomic mixed-operation apply, which does not exist yet.

### C. A branch-like world (overlay)

Proposal rows live in the entity and relation tables tagged with a changeset id.
A branch world reads live rows overlaid with the changeset; accept merges.

- Pro: the proposed state is fully queryable: views, search, rollups and the normal
entity page all show "as if accepted". Proposals can build on each other.
- Con: every read path must honour the overlay: four store backends, the ACL gate
SQL, search, rollups, `unique:`, the version sweep and the change feed.
Point-in-time reads show what this costs; branches are harder, because they also
write.
- Con: merge semantics across branches. Unreviewed content sits in shared tables,
one missed filter from a leak.

Verdict: too large for the benefit now. B leaves room for it: a later read-only
"preview overlay" can render one changeset over a view without storing it in the
graph.

## Recommendation

Option B, chosen by the project owner on 2026-12-12, in this shape.

### Changeset model

- `Changeset{ID, Proposer principal, Source (schedule name, MCP client, run id),
Model, Note, Status (open | submitted | accepted | rejected | partial |
expired), Created, Ops[]}`.
- `Op` kinds: `create` (type, face, pre-allocated id, properties, body), `patch`
(set and unset per property, each with its base value; body as text hunks),
`delete` (with base version), `relate` and `unrelate` (with relation
properties).
- Rename, attachments and file properties are out of scope for v1.
- A create gets its final id at propose time, so later operations in the same
changeset can reference it. Accept creates with that id and fails the op if the
id is taken.
- Each op stores the proposer's validation warnings, for the review screen and as
feedback to the AI.

### Where the interception sits

- A proposing writer at the wiring site, implementing the same consumer-side
interfaces the MCP tools (`mcp.EntityWriter`) and Lua (`lua.Mutator`) already
write through. It records operations instead of writing. Nothing below
`entitymanager` changes.
- At propose time `entitymanager` runs a new plan step: the proposer's ACL and
ceiling, field gate, structural and custom validation, transition rules. No
automations, no audit write, no store write. A proposer can only propose what it
could write itself.
- At accept, the reviewer's ACL is checked again per op, and the full write path runs.
- Every write path that a principal in proposal mode reaches and that does not record into a changeset is refused, fail closed. This covers at least comment-suggestion accept (`accept_comment_suggestion` and its HTTP route), attachment upload and delete, `convert_entity`, `run_action` with `apply: auto`, copies, rename, piles and leases writes that touch entities, and any write path added later. The refusal is decided from the compiled write mode at the request edge, not per tool, and a test lists every write tool and route and asserts it either proposes or refuses.

### Answers to the open questions

1. **Defaults per principal.** Proposal mode is a write mode compiled from policy at
load, not a runtime deny, so it fits the acl-ceiling rule.
   - A `writes: propose` key on a `client_baselines` entry. Remote MCP clients with a
typed JWT get it through their baseline. The default config ships with it on for
the agent baseline.
   - A scheduled script that declares the `ai` capability proposes by default. A
plain scheduled script writes live. `schedules.yaml` can override either way,
visibly.
   - Stdio MCP is the operator's own shell: live by default, `--propose` to opt in.
   - A client in propose mode cannot choose to write live. There is no per-call
override.
   - `llm:` actions keep `apply: propose` and `apply: auto`, and gain
`apply: queue`, which stores the proposal as a changeset.
2. **Automations run on accept, never on propose.** Triggers create entities, send
mail and call webhooks. Running them on unreviewed content would hand an
injected prompt the side effects proposal mode exists to block. Propose time
runs only pure validation.
3. **When the live entity changes meanwhile.** Each op keeps its base. At accept,
per property: live equals base, apply; live equals proposed, no-op; otherwise a
conflict the reviewer resolves (keep live, take proposed, or edit). Never a
silent overwrite. The body uses text hunks, like comment suggestions. A deleted
target makes the op stale. Renames follow through a lifecycle hook, as piles do.
The changeset page flags staleness as soon as the base moves. Changesets expire
after a configurable age.
4. **Creates, relations and deletes** are ops of their own (see the model). Ops form
a dependency graph: a relate to a proposed create needs that create. Rejecting
the create rejects its dependents, and the UI shows that before confirming.
5. **Review UI batching.** A Proposals inbox lists changesets with proposer, source,
model, age, counts and a stale flag. Submission pushes to a reviewer pile, so
the existing pile inbox carries the notification. The changeset page groups ops
by entity: new entities as cards with fields and relations, updates as property
diffs with conflicts marked, deletes in red. The reviewer selects per op, per
entity, or all, and may edit a proposed value before accepting. That matters for
a small model that gets one field wrong. Accept applies the selection in one
transaction on pg and reports errors per op. Entity pages show a "pending
proposals" badge linking to the changeset.

### Attribution and history

- The accepted write is the reviewer's write: `Principal` is the reviewer.
- Add `store.OriginProposal`, carrying changeset id and proposer, next to
`OriginCopy`. It flows into version rows through the existing origin columns.
- Add `ProposedBy` to `audit.Record`. Reject is audited too, without content.

### Reading proposals (ACL)

- The proposer reads its own changesets.
- A reviewer sees an op only if they may read its target entity, or, for a create,
may create that type. Ops they cannot see stay pending for someone else. The
changeset shows "n changes you cannot review" as a count; the proposer already
knows it and the reviewer learns no entity content.
- Caps per changeset and per proposer keep an AI from flooding the queue.
- Base and proposed values in a changeset are shown to a reviewer with the same field-level `visible:` and `redact:` rules as an ordinary read of the target entity. A value the reviewer may not read is redacted in the changeset view, and an op whose values are hidden cannot be accepted or edited by that reviewer.
- A principal in proposal mode may not accept, reject or edit ops of any changeset, its own or another's. The accept, reject and edit routes refuse it with 403 naming the write mode.
- Proposal content is untrusted; the review screen renders it with the same
sanitizing as entity content.

### Ticket breakdown

Decision: DEC-IVGE7QW. Feature: FEAT-98LY9H8.

1. TKT-0X9UBBP: changeset store (interface, fs-KV, sqlite, postgres, conformance suite).
2. TKT-DIQO7D9: entitymanager plan step, atomic mixed-op apply, proposal origin, audit `ProposedBy`.
3. TKT-TKAKN03: `writes: propose` in policy and schedules; `ai` capability default.
4. TKT-VZWBK1G: proposing writer for MCP and Lua; MCP changeset tools.
5. TKT-45J3MAF: HTTP API: list, show, edit op, accept selection, reject.
6. TKT-31MK2KR: review UI: inbox, changeset page, entity badge.
7. TKT-1D3WNR8: staleness, three-way conflicts, rename and delete hooks, expiry.
8. TKT-MF2KWZC: `llm:` action `apply: queue`.
9. TKT-5YB6FEN: docs.

Order: 1 and 3 first, then 2, then 4 and 5, then 6 and 7. 8 and 9 follow.
