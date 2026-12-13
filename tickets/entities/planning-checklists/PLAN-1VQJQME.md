---
id: PLAN-1VQJQME
type: planning-checklist
title: 'Planning: Plan changeset ops in entitymanager'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: `Changesets.Plan`, the op type, id reservation in the changeset store and in
`generateID`. Out: applying ops (TKT-A00VEE0), the proposing writer
(TKT-VZWBK1G), the HTTP API and wiring (TKT-45J3MAF).

**Acceptance Criteria:**

1. Plan writes no row and no audit record for any kind of op. Test: a store that counts writes and a recording sink.
2. Plan answers as an ordinary write by the same principal would: same error type for grants, field gates and transitions. Conflicts with an earlier op have their own error. Test: a table of invalid ops through both paths; the client ceiling and the relation gate on Plan alone.
3. Plan works for a client in proposal mode, while every live write stays refused.
4. A hidden row reads as missing, except for a create with a taken id, as in an ordinary create. A hidden property gives no base value and no warning.
5. Ops can build on earlier ops of the changeset: relate to a planned create, patch a planned create, patch a row twice.
6. A sequential id allocated for a proposal is not generated again, by Plan or by a live create.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:**

RES-AYRDB5E, decision DEC-IVGE7QW.

**Existing Solutions:**

No library applies. The work reuses the checks of the manager: `prepareCreate`,
`buildCandidateEntity`, the first half of `patchEntityOnce`,
`prepareRelationFrom` and `authorizeFamily`. `Manager.ValidateCreate` is the
existing dry run and shares its code with the real create in the same way.
`RowRefEdgeGate` is the existing shape of the relation gate.

Rejected: an overlay store in which Plan performs the real write. It would have
to answer graph queries, unique scans and rollups for rows that do not exist.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

1. `entitymanager` has its own op type with decoded values. It does not import `internal/proposals`. The review service converts.
2. Plan writes nothing: no row, no audit record, no job, no hook, no automation. This is what DEC-IVGE7QW says. The proposing writer audits a refused proposal (requirement on TKT-VZWBK1G).
3. No token over stored values leaves the server. Plan returns a version only for a delete, as server-only data. The API and MCP types leave it out, and no error text holds it. A patch has no version: its conflict rule compares the named properties.
4. The base of a property is its planned value: the stored value, with the earlier ops of the changeset applied. When Apply folds several patches of one property, only the first base is compared with the stored value.
5. Plan judges what one op can decide alone: grants, client ceiling, field and relation gates, structure, relation types, transitions, unique values. It does not enforce relation rules, capacity, scopes or ownership, because a legal move needs two ops. Apply judges the final state.

#### Interface

```go
type ChangeKind string // create, patch, delete, relate, unrelate
type ChangeOp struct {
    Seq     int             // set on earlier ops
    Kind    ChangeKind
    Type    string          // create: the type; patch and delete: filled by Plan
    Ref     entity.Ref      // create: empty id on an automatic id type
    Values  map[string]any
    Unset   []string
    Content *string
    Relation entity.RelationKey
}
type PlannedOp struct {
    Op          ChangeOp       // id, type and face resolved; values normalized
    Base        map[string]any // a missing key was not set
    BaseContent *string
    Needs       []int          // seqs of the creates this op depends on
    BaseVersion string         // delete only; server-only
    Warnings    []entity.Warning
}
func NewChangesets(m *Manager, edges RowRefEdgeGate) (*Changesets, error) // Nil: rejected for both
func (c *Changesets) Plan(ctx, earlier []ChangeOp, op ChangeOp) (PlannedOp, error)
```

`earlier` holds the open ops of the changeset in seq order, as Plan returned
them.

#### The planning handle

A copy of the manager, field gated, never elevated or a cascade, with:

- `planning` set. `authorizeAndAudit` then skips `refuseLiveWrite` and asks `acl.DecideProposal`. The flag sits on the handle, not on ctx, so it cannot reach other code.
- `audit.Nop` as sink.
- a store wrapper whose write methods and `Tx` return an error. A plan cannot write, even through a later edit.

`acl.DecideProposal(ctx, a, req)`: for `*Declarative`, `RequestFrom` and then
`AuthorizeProposal`. `NopACL` allows. Everything else denies, `ReadOnlyACL` and
nil included.

#### Per kind

| Kind | Steps |
| --- | --- |
| create | `prepareCreate`; id; `buildCandidateEntity` in advisory mode; `EnforceCreate`; unique check |
| patch | the read and merge half of `patchEntityOnce` (split off); normalize, computed, structure; `EnforceUpdate`; `checkRowRefs`; unique check |
| patch of a planned create | fold the create, its earlier patches and this one; run the create steps with the id given |
| delete | family read; `requireReadableRow`; `authorizeFamily`; edges and owned entities authorized as a cascade does; warning when the delete takes relations along |
| relate | edge gate; `prepareRelationFrom` with planned families; meta gate; refuse an existing edge |
| unrelate | source and target readable; edge gate; ACL; the edge exists |

The order of the read gate, the ACL and the field gate is the order of the
ordinary write, because the code is shared. A refusal has the same error type. A
hidden row reads as missing, except for a create with a taken id.

Refused at plan, with a message that says what to do: an op on a row that an
earlier op deletes; a delete of a planned create; a second op on one relation.

A patch returns only warnings on the properties it names.

#### Ids

`generateID` takes the higher of `HighestID` and the highest reserved number of
the prefix. The source is a new optional `Deps.ReservedIDs` with
`HighestReserved(ctx, prefix) (int, error)`. Live creates use it too. Without
that, one live create takes the id of the oldest open proposal, and that
proposal can never be accepted. The price is a gap in the numbers when a
proposal is rejected.

- `proposals.Store` gets `HighestReserved`: generated ids of creates in open and submitted changesets only. Withdrawn, stale and decided changesets reserve nothing.
- `Append` refuses a create whose generated id another open or submitted changeset holds (`ErrIDTaken`). An id the proposer chose is not reserved. The writer plans again.
- A random short id needs no reservation; `Append` catches the rare clash.
- `NewChangesets` refuses a manager without `ReservedIDs`.

One proposer holds at most 100 changesets of 200 ops, so it moves the numbers by
about 20,000 per round of changesets. The total over time is not bounded.

**Files to modify:**

- `internal/acl/proposal.go`: `DecideProposal`
- `internal/entitymanager/changeset.go`, `changeset_plan.go`, `changeset_store.go`: op type, plan per kind, read-only store
- `internal/entitymanager/manager.go`, `core.go`: split of `patchEntityOnce`, `planning`, reserved ids
- `internal/proposals` and both backends: `HighestReserved`, `ErrIDTaken`

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**

The op comes from a proposing client. Types, properties, ids and faces are
checked against the schema by the shared write checks. Earlier ops come from the
store and were planned by this code.

**Security-Sensitive Operations:**

| Threat | Mitigation |
| --- | --- |
| Plan reveals a hidden row or value | Shared gates in the order of a live write; base only for properties the field gate passed |
| A version token lets someone test guesses | Only for deletes, server-only; a test pins that JSON leaves it out |
| Warnings name hidden properties | A patch warns only about the properties it names; a create has no stored row |
| Quiet probing, because a plan leaves no row | Same answers as a live write by the same client; the proposing writer audits refusals and limits the rate |
| A plan becomes a write | Planning handle: store wrapper, Nop audit, no hooks or automation |
| The planning decision is used for a live write | Only the planning handle asks it, and its store cannot write; a test pins the calling files |
| Reserved numbers show that others propose | A gap shows a count, not content. Accepted |
| Filling the number space | Caps of the changeset store; allocation never fails on reserved ids |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**

- Every kind, against a store that counts writes and a recording sink; in live and proposal mode.
- Denied by grant, ceiling, field gate, edge gate, read-only and unmatched principal.
- A table of invalid ops gives the same error type from Plan and the ordinary method.
- Hidden row equals missing row; hidden property gives no base and no warning.
- Siblings: relate to a planned create, patch of a planned create, two patches of one property, delete after create, op after delete.
- Two creates get two ids; a reserved id is skipped by Plan and by `CreateEntity`.
- `proposalstest`: `HighestReserved` per status, `Append` refuses a taken id, also under a race.

**Edge Cases:**

An id in fused form with a face; a type with one face; a property that is unset
in the base; a rows property; an automatic id type with an
explicit id; no reserved ids at all.

**Negative Tests:**

Each refused sibling combination names the rule. A store method that writes
returns an error on the planning handle.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**

- Drift between Plan and the ordinary write. Mitigation: shared code and the comparison table.
- The split of `patchEntityOnce` changes behaviour. Mitigation: a commit without behaviour change, proven by the existing suite.
- Gaps in sequential ids after a rejected proposal. Accepted; the alternative is a proposal that can never be accepted.

Effort: l

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] ~~User-facing docs identified~~ (N/A: no user-facing surface yet)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: no user-facing surface yet)

**Documentation Impact:**

N/A: there is no user-facing surface until the proposing writer. TKT-5YB6FEN
holds the user documentation.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:**

Two reviews of the first version, on 2026-12-13. The findings are linked to the
ticket. Those about applying ops are requirements of TKT-A00VEE0.

## Changes after code review

- Only generated ids are reserved. A chosen id could move the numbering of live
  creates before any review.
- Plan also refuses: a unique value that an earlier op uses, a field the op kind
  does not use, and an id with a face in it.
- For relate and unrelate, the edge gate runs after the manager's own checks.
- A create returns all its warnings: there is no stored row to reveal.
- A rule that must read a planned create from the store is not refused at plan.
  The apply judges it.
- `enforce: write` rules and channel delete guards run at apply.
