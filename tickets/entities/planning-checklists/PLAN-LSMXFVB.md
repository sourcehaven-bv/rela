---
id: PLAN-LSMXFVB
type: planning-checklist
title: 'Planning: Proposers can infer that a hidden entity was deleted'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: what the proposal store and the proposing writer answer after a
delete or a purge, and the copied content. Out: who calls the erasure
(TKT-1D3WNR8), the close action of a reviewer (TKT-45J3MAF), timing, and what a
live write also tells.

**Acceptance Criteria:**
<!-- Each criterion must have a concrete test scenario -->
1. No answer differs between a hidden and a deleted entity, over the whole life of a changeset, while no reviewer accepts a change on it. Test: the table in `internal/proposer`.
2. The content and the id of an erased entity are gone from the stored bytes. Test: the store conformance suite, on file and Postgres.
3. A proposer who can read everything can still change its own changeset. Test: create and then patch.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: no larger feature)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** The status already hid part of it (`veiled`), and is
replaced.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
### Cause

A delete marks an op stale, and a stale op counts as decided. So a delete ends a
review: status, expiry, withdrawal and the caps then change. A purge removes the
op. Later ops in the same changeset are planned against the earlier ones, so
they answer differently too.

### Design

1. **`Erased` beside the state.** One store call, `EraseEntity(ctx, id, now)`, replaces `MarkStale` and `PurgeEntity`. For every op that targets or references the entity, in any state, it erases the content and sets `Erased`. State, claim, seq, status, expiry and revision of the changeset stay. A rename marks only a create without a content state stale; otherwise the apply decides. `OpStale` remains for that, and for the result of an apply.
2. **What is erased:** base and proposed values, body, warnings, base version, and the entity id, on each end that matches. An explicit marker per end says that its id was erased, since an empty ref does not marshal. Kept: kind, type, property names, whether there was a body, and the size that the op had before the first erasure. That size counts for the byte caps.
3. **An erased op** cannot be claimed or edited. An erased end never matches an id again, also not of an entity created later under the same id. The other end of a relation keeps matching, so a later rename or purge of it still reaches the op; `EntityRefs` leaves out the erased end only. An erased op can be rejected like any op whose effective state is pending; that clears a lapsed claim. A live claim stays; completing or releasing it gives back no content.
4. **The proposer's own creates** are left alone, and so are ops that build on one: they hold only what the proposer gave. A patch and a relation store the seq of the create in their changeset that they build on (`Op.Origin`, `FromOrigin`, `ToOrigin`); ids are never compared for this. Append refuses a seq that names no earlier create of that row. A create of another content state of an entity that the caller can read is not an own create (`AddsFace`). If the caller cannot read the entity, it is one, as it would be after a delete. A create stops being own once a reviewer accepted it, or accepted an op that builds on it: the entity is then stored. Accepting any other op that names the same id changes nothing, since that would show that the entity still existed.
5. **Appending** plans the new op only against earlier ops whose rows the caller can read now. Kept are: creates of a new id, a create of another content state while any state of that entity is readable, and ops that build on a kept create. Hidden and erased ops are left out in the same way, so the answer is the one of the gated reader: not found. A changeset can then hold two creates of one row. Applying both is refused (`foldRow`); the reviewer picks one.
6. **Describe** treats an erased end as one that the caller cannot read: `(not available)`, no state. `veiled` goes; the status and the expiry no longer depend on a delete.

Visible effect: a changeset whose targets were all deleted stays `submitted`
until a reviewer decides or its ordinary expiry, instead of `stale` for 7 days.
It keeps its place in the cap of its source. How long a submitted changeset may
wait is one constant, `SubmittedLifetime`.

### Left to other tickets, recorded there

- **TKT-45J3MAF:** "close changeset", authorised on the changeset and not on its targets. It rejects every undecided op, and answers the same for a hidden and an erased op. Without it nobody can decide an erased op.
- **TKT-1D3WNR8:** who calls `EraseEntity`: an idempotent job that is retried, queued in the transaction of the delete. It runs on a hard delete of the whole entity and on a purge, not on a soft delete, which can be undone. It repeats after the longest append, so a concurrent append cannot keep a copy. Deleting one content state of several is judged there.
- **TKT-5YB6FEN:** an id or a text of the entity inside a value of another op, or in the note, is not erased.

### Equality of hidden and deleted, per signal

| Signal | Why equal |
|---|---|
| Status, expiry, withdrawal | state and claim do not change |
| Caps on count and bytes | same status, same stored size |
| Number of ops, seqs, kinds, types, property names | kept |
| Submit, open | same status |
| Append | both ops are left out, and the gated reader answers |
| A finished run | every op is planned again; both answer not found |

Out of scope: what an ordinary live write also tells, such as an id or a unique
value that is taken.

### Compatibility

Production has no store yet, so no stored changeset needs a migration.

**Files to modify:** `internal/proposals` with both backends and its conformance
suite, `internal/proposer`, `internal/entitymanager` (planner mark and
`foldRow`), `internal/visibility` (rows of earlier ops), and the texts in
`internal/mcp` and `internal/lua`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** None new. A caller chooses ids, and gets the
answer of the gated reader for them.

**Security-Sensitive Operations:** Threat model:

- **Secret:** whether an entity exists (AGENTS.md, row-level rule).
- **Attacker:** a proposer (agent, MCP client, its user) that could read an entity when proposing a change on it, and has lost read access since.
- **Entry points:** show, list, submit, withdraw, open and append to a changeset; the caps; the moment a changeset expires.
- **Must not be told apart:** (H) the entity still exists, hidden, with its op undecided; (D) it was deleted or purged.
- **Also at stake:** a changeset copies entity content. After a delete or a purge the copy must go.
- **Out of scope:** timing; the accepted one-bit "has relations" answer of a delete; a caller who may still read the entity (it sees the delete by reading).

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
- Store conformance (file and Postgres): erase for each op kind, each op state and each changeset status; on one end and both ends; twice; a rename after it; content and id are gone from the stored bytes; size, count, status, expiry, revision and claim are unchanged; a claim is refused; a reject settles, also with a lapsed claim; an accepted create; a rename and a purge of the other end.
- Proposer: one table compares every answer for a hidden and a deleted target over the whole life: each kind of op, a new content state, before and after submit, each kind of later op on the same entity, a new content state of an entity that is hidden at planning, create and then patch of a readable one, a unique value, after each reviewer decision, on withdraw, at 7 and at 30 days. A separate test compares the capss.

**Edge Cases:** A relation with one erased end, an erasure that runs twice, a
lapsed claim, an id that is used again.

**Negative Tests:** Claiming an erased op and applying two creates of one row
are refused.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Another signal is missed: the table test compares the answers of the
proposer over many orders of steps, and three reviews looked for more. Effort: m.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** N/A: proposals are not turned on yet. TKT-5YB6FEN
writes the guide.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** all `review-response` entities linked to the ticket.
