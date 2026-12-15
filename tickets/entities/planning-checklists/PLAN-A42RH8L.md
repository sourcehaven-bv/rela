---
id: PLAN-A42RH8L
type: planning-checklist
title: 'Planning: Apply accepted changeset ops in one transaction'
started: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `Changesets.Apply` in `internal/entitymanager`: apply selected ops of one
changeset as the reviewer, in one store transaction.

Moved to TKT-45J3MAF, which owns the accept route: claim, digest of what the
reviewer saw, recording results with `proposals.Store`, and the audit of rejects.
Before this one, as tickets of their own: TKT-OS513VI (`ProposedBy` and the
origin kind) and the split of the write paths into prepare, write and follow-up.

**Acceptance Criteria:**

1. A selection of creates, patches, deletes, relates and unrelates is written in
   one transaction. Each gives the row, audit record and cascade that the
   ordinary write gives, and names the proposer.
2. A refusal names its op, and nothing is written on a store that rolls back.
   Every authorization runs before any save hook, except the rights of relation
   triggers. Those are decided in the transaction, before the relations are written.
3. A change that the reviewer left out or edited does not come back through a
   later op.
4. A live value that differs from the proposed base is a conflict. A value that
   is already there is not.
5. Relation rules, bounds, scopes, ownership and transitions judge the state
   after the whole selection.
6. `Record` runs in the transaction. When it fails, nothing is written.
7. A principal in proposal mode cannot apply.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: decided in DEC-IVGE7QW)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal write path)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal write path)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `CreateBatch` writes several rows in one transaction.
`PatchWithRelations` joins an update with relation changes and runs every check
before any write. `updateWork` and `deletion` (TKT-EQFIU0S) are the phases of an
update and a delete. `Changesets.Plan` (TKT-DIQO7D9) checks one op.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

### Contract

Apply(ctx, ApplyRequest) (*ApplyResult, error)

    ApplyRequest: Changeset id, Proposer, Ops (ALL ops of the changeset, in
      order, each with a state: selected, accepted, other), Record callback.
    ApplyOp: ChangeOp, Base, BaseContent, BaseVersion, TakeAlong (digest), EditedBy.

- Apply runs on `FieldGated(m)` with `WithRowRefEdgeGate` and store attribution,
  so refusals leave a `denied-write` record. Never on the planning handle.
- All or nothing on a store that rolls back. `*ApplyError` has one error per
  refused op. An op that applies has outcome `applied` or `already`.
- File and memory stores: a failure after a write returns the seqs written.
- `Record(txCtx, view, outcomes)` is required. It runs last in the transaction
  callback, writes through `view` only, and gets seqs and outcomes, with their
  warnings, but no proposed values.
  The caller holds a claim; `Record` fails when the claim is gone.
- `PreviewDelete(ctx, ref)`: read gate, then delete grant without a record. Ids
  and types of what goes along where both ends are readable, and a digest of that
  list. It always says that items the reviewer cannot see may go too.

### Steps

0. **Refuse** (op data only): proposal write mode (audited, as a live write), no
   changeset id, proposer or `Record`, nothing selected, more than
   `MaxBatchOperations` ops, `checkShape`, two ops on one edge, a delete without a
   face of a type with faces (also in Plan).
1. **Fold** (op data only), per row:
   - Per property, and for the body: the base of each later op must equal the
     value of the selected op before it, or of the selected create. Else the later op
     is a base conflict. So a change that was left out or edited never comes back.
   - A patch of a selected create becomes part of the create.
   - A row reference to an entity that a selected delete removes is refused.
   - An op that names an entity this changeset creates needs that create selected or
     accepted.
2. **Authorize**, all ops, before any hook; errors are collected:
   - read gate, ACL, field, content, edge and relation meta gates, custom id, type
     allowlist, delete grants, `checkRowRefs`, transition guard, scope clears
   - then, per row: stored type equals the op's type; base compare with
     `entity.SameValue`, absent equals null. The live value may equal any base in the chain
     or the final value. A property already at its final value is left out; a row
     without changes is `already`.
   - then deletes: family version. One fixed text when it differs. A missing or
     different `TakeAlong` is a conflict only for what the reviewer can read.
   - then overlap: an op on a row or edge that a selected delete takes along is
     refused, with a text that names no other entity. A selected delete of an owned
     entity merges into the delete of its owner.
   - An existing edge and a removed edge that is gone are `already`. A hidden end is
     reported as `DeleteRelation` reports it.
3. **Prepare**, per create and per row: save hook, automations that set values,
   validation in the deployment's mode, transitions, flow preparation, row refs on the
   final values. A transition refused by a condition on relations waits for step 4 when the
   selection changes edges. Last: channel guards. Each gives an undo; every
   failure and every retry runs all of them.
4. **Write**, in one `auditTx` with a deadline. All versions and digests are
   compared before the first write.
   1. deletes
   2. creates with their planned id, without a retry on another id, each followed by the values its on-create automations set
   3. checks, before the writes they judge: `WriteRecheck` per row; scopes, capacity,
      ownership (pending owners included) and relation rules over all edges and updated rows together
   4. edges, then transitions of updated rows, then updates (pinned to the version
      read in step 2)
   5. relation triggers; then `Record`
5. **Follow up**, after the commit, without the request's cancellation but with a time
   limit: versions, aliases, cascades, queued commit functions. Rows are read
   again. Errors are logged; the result carries a code per op.

A delete of a whole entity is soft where the store supports it, as in the web app, so a
reviewer can restore it. A face is deleted for good, and so is an entity on the file and
memory stores.

A delete is not judged by relation rules, as today. A unique value or id of a
soft-deleted row stays taken, as today.

Retry: once, from step 1 with fresh state, only when a judged row, relation, end or delete changed or an edge to
clear appeared (a typed error, not every `store.ErrConflict`).

### Reading inside the transaction

The ACL's face matcher and graph, the transition graph and the `related(...)` binder read
the outer store. On postgres they miss the writes of the open transaction and take
a second connection under the write lock. `lockFlowRuns` already solves this for flow runs.

The same here: at wiring these four get a reader that uses the transaction's view when
ctx is marked with `store.ContextReadsView`. Apply marks ctx from step 4.4 on, so a
delete in the selection cannot remove a role before it authorizes. Other writes
do not set the mark and behave as before.

A created source row that the reviewer cannot read fails the trigger step. It is not
skipped.

**Alternatives rejected:** Calling the ordinary writes one by one in a shared
transaction: their follow-ups and hooks would run before the commit, and each
would be judged without the ops after it. One transaction per op: an edge and
the status that needs it could then never be accepted together.

**Files to modify:** `internal/entitymanager` (new `changeset_apply*.go`;
`joinedreplace.go`, `changeset_plan.go`), `internal/store` (the mark on ctx),
`internal/appbuild` (readers that follow the transaction).

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** The ops come from the changeset store and may
hold values that the reviewer edited. Each is checked again in full as a write
of the reviewer.

**Security-Sensitive Operations:**

| Threat | Mitigation |
| --- | --- |
| A change the reviewer left out or edited is applied | Chain rule in step 1 |
| The proposer accepts its own change | Proposal mode refused in Apply itself |
| The reviewer gets rights it lacks | Field-gated manager; every check of the ordinary write; `WriteRecheck` in the transaction |
| A relation in the selection grants the right for its own trigger, or for a guarded transition | Stored rows are judged on the state from before the transaction, created rows before the relations are written. This does not hold on the file and memory stores: they have no separate state from before the transaction, so the current state is judged there |
| A moved relation clears others unseen | `ClearsError` until agreed; a fixed warning about hidden ones |
| Applies wait for each other on a small pool | Tested with six applies on two connections |
| A conflict reveals a hidden value | Compare after the gates; the error names the property |
| A delete conflict reveals that a hidden value changed | One bit, with a fixed text, after delete authorization. Accepted and documented |
| A delete takes along what the reviewer did not see | Opt-in and digest over the readable part; a fixed remark about hidden items; faces one by one |
| An op relies on another entity than proposed | Create selected or accepted; type compared after the read gate |
| A hook runs for a refused selection | All authorization first; later refusals only for values that hooks or automations changed |
| A channel is lost for a refused selection | Guards last; undo on every failure |
| A long transaction blocks writers | Preparation outside; op limit; cap on rows and edges taken along; deadline |
| Proposer missing from the record | Refused without; TKT-OS513VI carries it to automations and jobs |
| Automations act for the reviewer on content an AI wrote | Accepted in DEC-IVGE7QW; the review names such automations (TKT-45J3MAF) |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** On memstore, sqlite and postgres. Per kind: same row, audit, versions and cascade as the
ordinary write.

- Fold: middle op left out or edited, for a property, the body and a patch of a
  create; live equal to a value in the chain; patch accepted earlier.
- Joint: move a bounded edge; status and edge together, with `has_relation` and
  `related(...)`, added and removed; new owner; two owners in one selection.
- Triggers: `set` and `check` on a created source under a relation-scoped read grant;
  `set` on a row that is also updated; on-create automation and trigger on one property.
- Deletes: shared edge; child and owner; one face; taken id and unique value; digest
  changed by a visible and by a hidden edge; channel restored after a failing `Record`.
- Gates: hidden and read-only property, body, relation property, each with one
  `denied-write` record; no hook call when a gate refuses.
- Edges: hidden target, existing, gone, created by a row ref, scope clear.
- Rollback: failing `Record` and failing last update. Commit functions run once, and
  never after a rollback.
- Races: two applies; apply against a live patch; flow start between steps 2 and 4.
- Cancelled request after the commit; the largest selection with two connections.

**Edge Cases:** In the list above.

**Negative Tests:** In the list above, under Gates, Rollback and Races.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** The apply can drift from the ordinary writes. It reuses their phases
and checks, so a change to an ordinary write reaches the apply too. Effort: l.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: nothing calls it yet; TKT-5YB6FEN writes the guide)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: see above)

**Documentation Impact:** `internal/entitymanager/AGENTS.md`.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-4F1RDWN, RR-8XZ09YM, RR-993AJX3, RR-9LKM5D7, RR-9S1BTB2, RR-BJ1WWXR, RR-G3IVKO8, RR-GEDFNXF, RR-GP328O4, RR-HUMX1DO, RR-JMBWCKC, RR-KKLAVR6, RR-KT7QWO5, RR-MQSY8RT, RR-N7803VZ, RR-RII3VCY, RR-Y6LPDXQ, RR-YER570G
