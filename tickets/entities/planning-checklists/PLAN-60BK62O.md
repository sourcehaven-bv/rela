---
id: PLAN-60BK62O
type: planning-checklist
title: 'Planning: Record the proposer in audit and version history'
started: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the proposer of an accepted change in the audit log and in the
version history of entities and relations, the same for writes by an automation
or a background job that the change triggers, and showing it in the API, the
CLI and the web app.

Out: setting the value (TKT-A00VEE0). Steps of a flow that a change starts:
they run later, from the stored run. The record that creates the run names the
proposer, and every step record names the run. The version that the purge of a
soft delete writes later: the audit record of the delete names the proposer. The change feed
(`/_changes`). Versions of a project that were
made by git (the file store has no version history of its own).

**Acceptance Criteria:**

1. A write under a proposal gives an audit record with `proposed_by`: the
   changeset, the proposer's identity, user and tool, and who edited the op.
   A write that the manager denies under a proposal has it too.
2. The entity or relation version of that write names the changeset and the
   proposer's user and tool, on postgres and sqlite, for create, update, delete
   and rename. Writes inside the quiet window share one version, which names the
   last one; the audit log is complete.
3. A later direct write has none of it.
4. Writes by an automation, a cascade and a background job that the change
   triggers carry it. A run of a job that covers several saves names what the
   latest of them had: its changeset, or none.
5. The history API, `rela history` and the web app show the proposer.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: decided in DEC-IVGE7QW)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal data model)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal data model)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `audit.FlowStep` with `audit.WithFlowStep` and
`audit.Stamp` puts a ctx value on every write record. `store.Attribution` and
`store.Origin` carry a write's author and mechanism from the manager to the
row, where the version sweep reads them. The hop count in the trigger token of
a background job is kept for a save that collapses into a queued job.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

1. `audit.Proposal{Changeset, Identity, User, Tool, EditedBy}`, with
   `audit.WithProposal` and `audit.ProposalFrom`. `audit.Stamp` sets
   `Record.ProposedBy` (a pointer, JSON `proposed_by`, omitted when absent).
   `WithProposal` cleans and caps the strings, so every copy is clean;
   `sanitize` does it again for the sinks.
2. `store.Proposal{Changeset, User, Tool}`, with `store.WithProposal` and
   `store.ProposalFrom`. `withStoreAttribution`, which every write of the
   manager passes, also sets it from the audit value, also for an unknown
   principal. `DeleteRelation`, the deletes, rename and restore do not call it
   today; they will. An update that a `relation_removed`
   trigger makes then also gets its author, which is missing today.
3. One nullable TEXT column `proposal` (JSON text) on `entities`, `relations`,
   `entity_versions` and `relation_versions`, in pgstore and sqlitestore. Every
   statement that writes the attribution columns writes this one too, so a
   later direct write sets it to NULL. The sweeps and the capture for a version
   tag copy it to the version. The sqlite tables for soft-deleted rows get it
   too; postgres keeps the whole row. Point-in-time reads select it.
4. `VersionMeta`, `VersionInput`, `RelationVersionMeta` and
   `RelationVersionInput` get `Proposal`. The version hooks for rename and
   delete fill it from the ctx.
5. `automationJobPayload` gets `Proposal`, and `run` puts it back on the ctx.
   Who edited the value stays out of the payload. The trigger token holds the
   changeset id of its own save, as `<nonce>.<base64url>/<hops>`, so an older
   binary still reads the hops. A run that handles a later save than the one
   that queued it names that save's changeset alone, or nobody for a direct
   save. A save never inherits the proposal of an earlier one: naming someone
   who did not propose it is worse than naming nobody. The token holds no name,
   because tokens are never deleted.
6. The history endpoints return `proposed_by` with `changeset`, `user` and
   `tool`, in the list and in a single version. `rela history`,
   `rela relation-history` and the Lua history binding return it too. The web app shows
   "proposed by" in the entity history, the relation history and the audit
   view, in English and Dutch.

Alternatives rejected:

- An origin kind, as DEC-IVGE7QW names it. A copy that an automation makes has
  an origin of its own, so one of the two facts would be lost, and relations
  have no origin. The decision text is updated.
- JSONB on postgres: a NUL character in a name would fail the write.
- Three columns instead of one: nothing queries on them.
- The changeset in the idempotency key of the job: two jobs could then run for
  one face at the same time.

**Files to modify:** `internal/audit`, `internal/store`,
`internal/store/pgstore` (migration 0059), `internal/store/sqlitestore`,
`internal/sqlitedb`, `internal/entitymanager` (`attribution.go`, the version
hooks), `internal/appbuild` (`automationjobs.go`, the version recorders),
`internal/httpapi` (history), `internal/cli` (history), `internal/lua` (history), `frontend`,
`internal/store/storetest`, `docs-project`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Threat model:** Assets: a truthful record of who proposed a change, and the
names of people. Actors: a proposer that wants to hide or to name someone else,
a reader of the history, a script in a background job.

**Input Sources & Validation:** The values come from the stored changeset,
whose proposer was set from the resolved principal, never from the request
body. No request field, Lua binding or MCP argument sets the ctx value. The
audit sinks clean the strings as they clean the principal.

**Security-Sensitive Operations:**

- The value grants nothing. No ACL decision, validation or predicate reads it.
  The reviewer stays the principal of the write.
- Forging: a script in an accepted change cannot change or drop the value,
  because Lua has no access to the ctx. A job runs as its own identity and
  carries the value only for the record. The job table and the trigger token
  are written by the server only.
- Read-out: the history already shows the user and tool of the author to every
  reader of the version. The proposer follows the same gate. The history
  shows neither the resolved identity nor the editor. The audit log does, and
  needs `audit:read`. The changeset
  id is shown: it says that a change was proposed, which the proposer's name
  says too, and it opens nothing, because TKT-45J3MAF gates the changeset.
- A version that cannot be decoded shows no proposer and logs a warning; it
  does not fail the read.
- Retention and erasure: the trigger token holds the changeset id, not a
  person. The job payload names the proposer next to the user who saved, for as
  long as the queue keeps the job. The column lives and is purged with its version row,
  and the audit field with its record.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**

1. Manager tests with the memory sink: create, update, delete, relate, unrelate,
   a cascade, an unrelate whose trigger updates the source, and a denied write under `audit.WithProposal`. The sink
   conformance suites write and read `proposed_by`.
2. `storetest` suites next to the sweep origin tests, for entities and
   relations, run by postgres and sqlite, plus a delete and a rename through
   `VersionInput`.
3. The same suites: a direct edit after a proposed one gives a version without,
   and on sqlite a soft delete with restore keeps the value.
4. Job tests: payload round trip; foreground; a direct save that collapses into
   a job of a proposal, and the reverse.
5. Handler, CLI and frontend tests with and without the value.

**Edge Cases:** Two writes inside the quiet window give one version, with the
author and proposer of the last one; the audit log keeps both. Rows from before
the migration read as "no proposer". A token written by an older binary names no
changeset.

**Negative Tests:** Control characters and very long names are cleaned in the
audit record. A broken JSON value in the column reads as no proposer. A payload
with a broken proposal still runs the job.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A statement that writes rows but forgets the column would keep an old
proposer on a direct edit: the conformance suites cover every write path that
sets attribution.

A rolling deploy on postgres: an older binary updates a row and keeps the old
`proposal`, or captures a version without it. So the release that can accept
changes must come after the release with this ticket (requirement on
TKT-45J3MAF, which adds the first caller). Migration 0059 only adds nullable
columns with `IF NOT EXISTS`: a short exclusive lock, which waits for running
transactions, as with earlier migrations. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** `GUIDE-audit-log` (the field and the job rule),
`GUIDE-postgres-backend` (version history), `GUIDE-cli-reference` if it shows
the history output.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan
