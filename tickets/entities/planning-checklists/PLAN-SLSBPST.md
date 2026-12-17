---
id: PLAN-SLSBPST
type: planning-checklist
title: 'Planning: Proposing writer for MCP and Lua'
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

A principal in proposal mode can today write nothing. This ticket lets it
propose through MCP and through scheduled scripts. The nil-checked wiring lands
in `appbuild`, the CLI, `dataentrywire` and the scheduler, but production sets
no changeset store yet, so production still refuses. TKT-45J3MAF turns it on.
The purge hooks of TKT-1D3WNR8 must be there first, because proposals copy
content.

Out: `rename`, attachments, `lua_eval`, `lua_run`, `run_action`, batches,
elevated bindings and `for_each` stay refused in proposal mode.

**Acceptance Criteria:**

1. A client in proposal mode creates, changes, deletes, relates and unrelates
through MCP. The graph stays the same, and the result names the changeset.
2. A later op can build on an entity that the changeset creates.
3. A scheduled script in proposal mode ends in one submitted changeset. A failed
script leaves none. A repeated run makes no second one.
4. A proposer can show, submit and withdraw its own changesets and no others.
5. Every write tool, route and binding proposes or refuses.
6. Without a changeset store, all writes of a proposer are refused as before.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-AYRDB5E

**Existing Solutions:**

- `Changesets.Plan` (TKT-DIQO7D9) has all checks; `internal/proposals` has the store.
- `internal/lease` shows the optional MCP tools and the identity key.
- No library fits; the parts are specific to rela.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

1. `internal/proposals`
   - `Append` and `RemoveLast` take the revision the caller planned against. When the changeset
has moved on it returns `ErrChanged`, and the writer plans again.
   - `RemoveLast(id, proposer, source, seq)` removes the op `seq` of an open
changeset, only when it is the last op, and raises `SeqFloor`.
   - `Discard(id, proposer, source)` removes an open, never submitted changeset.
   - `Transition` takes the proposer too. A changeset of another proposer, an
expired one and a missing one all give `ErrNotFound`, also in `Append`.
   - A relate op may carry a body.
2. `internal/entitymanager`
   - `PlannedOp.TakesRelations` reports that a delete removes the whole entity
along with relations. The warning has a constant text without a count.
   - An exported check tells whether ctx carries a write token or expectation.
3. `internal/proposer`, new package
   - `Writer` has the methods of `mcp.EntityWriter` and `lua.Mutator`. Each call
becomes a `ChangeOp`, is planned against the earlier ops of the session and
recorded. What it cannot carry is refused, never ignored: `UpdateEntity`,
`RenameEntity`, an expectation or write token, an expected version, a list
position, removal of relation properties, id prefix, template variant.
`WriteExternalRefs` is a permission, not a request: it is ignored, and `Plan`
refuses a change of an external reference.
   - `Switch(live, proposing)` picks per call by `writemode.From(ctx)`.
   - `Session` travels on ctx. Without one, or for another principal than the
one on ctx, `Writer` refuses. It has the planned ops, the receipts, a lookup of
the rows it creates, and an overlay of proposed values on a read row.
     - Stored session (MCP): each op is appended at once.
     - Buffered session (scripts): ops stay in memory. `Finish` stores and
submits them in one go when the script succeeded, and drops them when it did
not. No ops: nothing is stored.
   - Codec between `ChangeOp` and `proposals.Op`. Warnings are cleaned, cut and
capped for storage; the receipt keeps the full text.
   - `IdentityOf(principal, source)` is a hash over `principal.Identity`, the
principal type and the sorted scopes, plus the task for a schedule. An
unstamped, zero or unknown principal is refused.
4. MCP
   - `addTool` gets a third class, the proposing tools: the five entity and
relation tools, `submit_changeset` and `withdraw_changeset`. They are allowed
only when `Deps.Proposals` is set.
   - For the five, the wrapper opens the session and pins a derived snapshot. Its
`GraphReader` also answers `WriteTarget`, `Resolve` and `Family` for rows the
session creates. No handler changes.
   - The wrapper judges by receipt. With a receipt it always reports the proposal,
also when the handler failed afterwards. Without one, a success is an error.
   - Argument `changeset`: an id. Stdio keeps one changeset per process when it is
absent. HTTP has no session, so there an absent argument starts a new one. The
receipt and the tool description tell the client to pass the id on. Live mode
refuses the argument.
   - `show_changeset` (read) lists the caller's own changesets, or the ops of one:
number, kind, type, target, property names, state. It shows no values, so
neither stored rows nor a reviewer's edit can leak. The changeset tools are
registered only when `Deps.Proposals` is set.
5. Lua
   - Lookups in `resolveWriteTarget` and `writeTargetReadable` also accept rows
the session creates. The reader itself is not wrapped.
   - After a proposed write the binding returns the row as the script may read it
with the proposed values on top.
6. Scheduler
   - `runEngine` opens a buffered session when `writemode.From(ctx)` is proposing
and a proposer is set, with source `schedule:<task>`.
   - The changeset id is derived from the task, its `run_as` and the attempt id that the scheduler state keeps until a success, so a retry after a crash finds
the submitted changeset instead of making a second one.
   - The caps are checked before the script starts, so that a blocked run does not
repeat AI calls or mail. The message says to review or withdraw first.
   - `Finish` runs with `context.WithoutCancel` and a time limit, also after a
panic. A failed store fails the run.
   - `for_each` with `writes: propose` is refused at load, and at run when the mode
comes from a baseline. A task name too long for the source label is refused.
7. Listing tests: every write tool, binding and route proposes or refuses. The
route test gets the missing probes and methods, and fails for a registered write
route without a probe.

**Order of one op:** rate limit → size checks → `Plan` → codec and `CheckOp` →
record → for a stored generated id: is it still free in the entity store →
receipt. `ErrIDTaken`, `ErrChanged` or an id that is taken: undo and plan again,
at most 3 times. When the op cannot be undone because a later op came in, it
stays: the apply refuses a create of an id that exists and all ops that build on
it. The caller gets an error.

A buffered session does these store checks in `Finish`. If an id was taken, the
run fails and the scheduler tries again.

**Rejected:** storing the ops of a script while it runs (leaves parts behind
after a crash); joining the newest open changeset over HTTP (mixes clients).

**Files to modify:** `internal/proposals` and its backends, `internal/proposer`
(new), `internal/entitymanager`, `internal/mcp`, `internal/lua`,
`internal/scheduler`, `internal/appbuild`, `internal/cli`,
`internal/dataentrywire`, tests in `internal/httpapi`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** tool arguments and script calls. They get the
size checks of the changeset store and all checks of a live write.

- Rate: per proposer identity and process, 300 at once and 5 per second after. A user gets three times that over all clients. Adding to a stored changeset takes two tokens. The
table of identities is bounded and drops full buckets first.
- Open changeset: 7 days for MCP. Submitted: 30 days.
- The caps of the store hold. A schedule fails while 20 of its proposals wait for a review.

**Security-Sensitive Operations:**

| Threat | Measure |
| --- | --- |
| A proposer writes live | `Switch` picks by ctx; `writemode.With` only tightens; the manager refuses a proposing ctx itself; unwired parts refuse |
| A new tool, route or binding writes live | Unclassified ones are refused; listing tests |
| Reading or changing another's changeset | Every write of the proposer matches its identity, and the writer checks the owner on reads; foreign, expired and missing answer the same |
| Two clients of one user with different rights | Type and scopes are in the identity; no implicit join over HTTP |
| An op retargets to a live entity | `Append` and `RemoveLast` fail when the changeset moved on; a create that lost its id stays and blocks what builds on it |
| Probing hidden data through `Plan` | Same checks and messages as a live write; constant delete warning; audit of every refusal; rate limit |
| Values leak through `show_changeset` | It has no values |
| Flooding | Caps per op, changeset, source, identity and store; schedules have an identity per task; `for_each` refused |
| Prompt injection in proposed text | Text stays data; a person decides |
| A failed script leaves half a proposal | Ops are stored only on success |
| Copies outlive an erasure | Production waits for the purge hooks |

Residual, documented in `docs/acl-security.md`: a script with `http` can call
rela's public address, and a token without a listed `principal_type` writes
live.

`Writer` rejects a nil sink. Every refused plan gives a `denied-write` record
marked as a proposal, without values. Refusals by the rate limit are recorded
once per minute and identity.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** unit tests per criterion on the new package; the store
conformance suite on every backend; one end-to-end test each for stdio MCP, HTTP
MCP and the scheduler through the production wiring; listing tests for criterion
5.

**Edge Cases:** two calls on one changeset at once; an id taken by a live
create; a script that proposes nothing, panics or is cancelled; a run that is
repeated; an entity with several faces; a handler that fails after the op was
stored.

**Negative Tests:** a foreign, expired or missing changeset; no session; another
principal than that of the session; every field that cannot be carried; caps and
rate limit; `changeset` in live mode; `for_each` in proposal mode.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** the overlay of proposed rows must not reach ordinary reads, so only
the five tools get it. Effort: l.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** AGENTS.md notes for the new package. TKT-5YB6FEN
writes the guide.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-TP50DAC, RR-IXGO52J, RR-FS745N5, RR-AFZGPDF,
RR-HBOTMOB, RR-SWHQ2BW, RR-SUCOHUL, RR-LDTA50Z, RR-2JNA437, RR-S8SWTY5,
RR-DJO763B, RR-FXSIZI5, RR-P3T1DJ2, RR-V35YKOJ, RR-GFXFTRP
