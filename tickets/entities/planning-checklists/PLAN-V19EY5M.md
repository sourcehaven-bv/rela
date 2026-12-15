---
id: PLAN-V19EY5M
type: planning-checklist
title: 'Planning: Changeset store for proposals'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In scope: package `internal/proposals` (types, input checks, `Store` contract),
the KV backend `kvproposals` (fs, memory, sqlite, desktop), the PostgreSQL
backend `pgproposals` with migration 0056, and the conformance suite
`proposalstest`. Wiring the backend in appbuild moves to TKT-45J3MAF, its first
consumer: a constructor with no caller fails the unused lint.

Out of scope, each in its own ticket: the service with ACL (TKT-45J3MAF), the
plan/apply step in entitymanager (TKT-DIQO7D9), the write mode (TKT-TKAKN03),
the proposing writer (TKT-VZWBK1G), wiring the rename, delete and history-purge
hooks to the store (TKT-1D3WNR8; this ticket provides and tests `RenameEntity`,
`MarkStale` and `PurgeEntity`), and the tenant export of changesets (TKT-45J3MAF; the store
offers `List` and `Get`, which the export reads).

**Acceptance Criteria:**
1. Every backend passes `proposalstest.RunAll` (pg under a schema-pinned pool).
2. Create, append, get, list, transition, decide, edit, rename, drop and
expire behave as the `Store` godoc says; refused input changes nothing.
3. Caps hold under concurrency: 20 goroutines appending to one changeset never
exceed `MaxOps`; 20 creates by one proposer never exceed `MaxOpenPerSource`.
4. Claiming ops is conditional: of two concurrent claims of one op,
exactly one wins.
5. Expired changesets are absent from every read and removed by later writes.
6. Changesets in one pg schema are invisible from another.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-AYRDB5E; decision DEC-IVGE7QW.

**Existing Solutions:**
- `internal/lease` + `kvlease`/`pglease`: caller-supplied `now`, `Instant`
normalization, exported `Check*` validators, caps, conformance suite. Copied.
- `internal/piles` + `kvpiles`/`pgpiles`: one KV document under a mutex plus a
`filelock` locker; pg rows in the tenant schema without foreign keys to
entities; per-owner advisory lock scoped by schema. Copied.
- `internal/comments`: conditional `SetResolved` claim. Same shape for
`DecideOps`.
- `internal/actionproposal`: `Value{Property, Current, Proposed}`. The op
value keeps that shape (`Base` instead of `Current`).
- No library: the store is a small CRUD contract over KV and SQL.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

`internal/proposals` imports only `entity` and the standard library.

- `Changeset{ID, Proposer{Identity, User, Tool}, Source, Model, Note, Status,
Created, Updated, Expires, Ops}`. Status: open, submitted, accepted, rejected,
partial, withdrawn, stale (all ops went stale and none was accepted or
rejected). The id is minted by the caller (`CS-` plus random), checked
by `CheckID`.
- `Op{Seq, Kind, Target entity.Ref, Type, Values []Value, Body *Text,
BaseVersion, Relation *Relation, Warnings, State, DecidedBy, Decided}`. Kind:
create, patch, delete, relate, unrelate. State: pending, accepted, rejected,
stale. `Value{Property, Base, Proposed json.RawMessage, Unset}`. `Text{Base,
Proposed}` keeps whole texts; hunks are computed when shown (TKT-1D3WNR8).
`Relation{Type, From entity.Ref, To string, Values}`.
- `Store` (each method takes `now`; times normalized with `Instant`):
  - `Create(ctx, cs, now)`: status open, no ops. `ErrLimit` past
`MaxOpenPerSource` (open + submitted changesets per proposer identity and
source), `ErrFull` past `MaxChangesets`. Source is a label, not an
authentication boundary: every run sharing a `run_as` identity is one proposer
to the ACL.
  - `Append(ctx, id, identity, source, ops, now)`: only while open and only
for the same identity and source; assigns `Seq`; `ErrLimit` past `MaxOps` or
`MaxChangesetBytes`; all or none.
  - `Get(ctx, id, now)`; `List(ctx, Filter{Proposer, Statuses, Entity},
Page{After cursor, Limit}, now)` returns summaries with op counts, newest first
by `(Created, ID)`, and a next cursor. The export iterates pages.
  - `Transition(ctx, id, from []Status, to, expires, now)`: only the moves in
the published table (`CanTransition`): open to submitted or withdrawn, submitted
to withdrawn. Accepted, rejected and partial are derived by the decide calls
only.
  - Deciding is a claim in three steps, because the apply runs in the
entity store's transaction, not in this store's: `ClaimOps(ctx, id, seqs, by,
token, until, now)` moves pending ops to applying (all named ops or none, else
`ErrConflict`); `CompleteOps(ctx, id, token, results, expires, now)` moves the
claimed ops to accepted, rejected or stale and derives the changeset status once
none is pending or applying; `ReleaseOps(ctx, id, token, now)` returns them to
pending. A claim past `until` reads as pending again. A crash between the entity
commit and `CompleteOps` therefore leads to a second apply, which the apply
makes harmless: a create whose id exists, a patch whose live value already
equals the proposed one, a delete of a missing target and a relate that exists
are no-ops (TKT-DIQO7D9 pins this). Rejecting needs no apply and uses
`RejectOps(ctx, id, seqs, by, expires, now)`.
  - `EditOp(ctx, id, seq, values, body, by, now)`: pending ops only; replaces
the proposed side, keeps the base, records `EditedBy` and `Edited`, and
re-checks the size caps.
  - `RenameEntity(ctx, from, to, now)` rewrites op targets and relation
endpoints; a pending create op whose allocated id is `to` becomes stale. JSON
property values that hold entity ids are not rewritten; the apply's conflict
check catches them.
  - `MarkStale(ctx, id, now)` after an entity delete: pending ops that
target or reference the entity become stale; content stays for the reviewer.
`PurgeEntity(ctx, id, now)` after a history purge or erasure: removes every op
that targets or references the entity, base values included.
  - `Close()`.
- Expiry: every changeset carries `Expires`; reads filter on `now`. Writes
prune expired changesets first, in pg with `DELETE ... WHERE id IN (SELECT ...
FOR UPDATE SKIP LOCKED)` before any row lock is taken, so two writes never wait
on each other's prune. No reaper.
- Caps (contract constants, enforced by every backend): `MaxOps` 200,
`MaxOpenPerSource` 20, `MaxOpenPerIdentity` 100 (withdrawn and stale changesets
count too, and expire within `MaxUnreviewedLifetime`, 7 days), `MaxChangesets` 2000, `MaxValueBytes` 16 KiB,
`MaxTextBytes` 256 KiB, `MaxChangesetBytes` 2 MiB (computed as `Size(ops)` when ops are added or edited),
`MaxWarnings` 20, `MaxNoteRunes` 500, `MaxPage` 200.
- `Relation.To` is an entity id without a face: a relation's target is always
the entity (content-states guide, step 3). `From` is a `Ref` because a
content-scoped relation belongs to one face.
- Consumers (the service, the hooks) declare their own narrow interfaces;
`proposals.Store` is the backend contract, as `lease.Store` is.
- `kvproposals`: one JSON document under `proposals.json`, mutex plus a
`Locker`, read-modify-write per call (kvpiles pattern).
- `pgproposals`: tables `changesets` (the whole changeset as JSON in a BYTEA `doc`, a
`summary` without op values for list pages, and the filter columns),
`changeset_refs` (one row per referenced entity id, indexed) and
`changeset_counters` (one row). One JSON document per changeset keeps the state
machine in Go, shared with the KV backend; ops are at most 200. `Create` locks
the counter row, which serializes both caps with one lock order; append, claim,
complete, release, reject and edit lock the changeset row `FOR UPDATE`.
- appbuild: not wired yet; TKT-45J3MAF adds the backend choice next to
`leaseBackend` and `pilesBackend`.

Alternatives rejected: one KV key per changeset (state.KV cannot list keys, so
List would need a second index document that can drift); storing changesets as
graph entities (DEC-IVGE7QW).

**Files to modify:**
- new: `internal/proposals/{proposals.go,check.go}`,
`internal/proposals/proposalstest/proposalstest.go`,
`internal/proposals/kvproposals/kv.go`, `internal/proposals/pgproposals/pg.go`,
`internal/store/pgstore/migrations/0056_changesets.sql`
- `.testcoverage.yml`, `.go-arch-lint.yml`, `internal/store/pgstore/status_test.go`

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- All content comes from untrusted automated writers (AI output). The store
validates shape and size, never meaning: `CheckChangeset`, `CheckOp`.
- Ids: `CheckID` (`^CS-[A-Z0-9]{6,16}$`). Entity refs: `entity.Ref` parsed by
the caller; the store refuses an empty id.
- Text fields shown in lists (`Source`, `Model`, `Note`, `Warnings`): valid
UTF-8, bounded, no control or bidi characters (lease `CheckStatus` rule).
- Values: valid JSON, at most `MaxValueBytes`; bodies at most `MaxTextBytes`.
- Invalid input returns `ErrInvalid` with the rule, never the value.

**Security-Sensitive Operations:**
- The store does no authorization: the service (TKT-45J3MAF) does, fail
closed, including field redaction and refusing accept to principals in proposal
mode (sourcehaven-bv/rela#351). `Append` matches the proposer identity so a
changeset cannot be extended by another principal even if a caller forgets.
- Resource exhaustion by a flooding writer: per-changeset, per-proposer and
per-store caps, enforced atomically.
- Tenant isolation: pg tables in the tenant schema. `Create` locks the one
`changeset_counters` row of that schema; there are no advisory locks.
- Data lifecycle: expiry removes changesets. `MarkStale` (after a delete)
keeps the copied content until expiry; only `PurgeEntity` (after a history purge
or an erasure) and `PurgeProposer` remove it earlier; pg tenant erase drops the schema.
- Logs: no value or body is logged.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** `proposalstest.RunAll` covers AC1-5 for each backend; pg
adds schema isolation (AC6); `internal/proposals/proposals_test.go` tests `CheckText`,
`CheckValues` and `CheckOp` directly, and the other validators run through the
backend suite.

**Edge Cases:** empty ops list (refused); op on a faced type with a face; append
after submit (refused); decide with an unknown seq (ErrConflict, nothing
changed); edit a decided op (refused); rename onto an id already in ops; drop
leaving a changeset with no ops (kept, status unchanged); U+2028, U+0085, bidi
controls and NUL in note and warnings (refused); value exactly at and one byte
over the cap; expiry exactly at now (expired).

**Negative Tests:** wrong identity on append; transition from a status not
listed; duplicate id on create; caps at the boundary, sequential and concurrent.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- KV document size: bounded by the caps (worst case about 2000 x 200 x 16 KiB
is too large in theory). Mitigation: a per-changeset byte cap
`MaxChangesetBytes` 2 MiB and the store-wide cap; the KV tier is the developer
tier.
- Contract drift between backends: one conformance suite, run by both.
- Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] N/A - Internal change, no user-facing docs needed (TKT-5YB6FEN covers
the feature docs)

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** 12 findings (2 critical, 6 significant, 3 minor, 1
nit), all folded into the approach above; review-responses linked to
TKT-0X9UBBP.
