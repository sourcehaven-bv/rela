---
id: PLAN-8LLEXBQ
type: planning-checklist
title: 'Planning: Proposals follow deletes, purges and renames'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: deletes, purges, renames and moves of entities reach the
changeset store; a command per user; audit. Out: conflicts and staleness at
accept (TKT-1D3WNR8), and turning the store on (TKT-45J3MAF).

**Acceptance Criteria:**
1. A hard delete, a final purge and a history purge erase the content and the id; a soft delete does not. Test: production wiring on three backends.
2. A rename and a move of a content state are followed, also by migrations. Test: as 1.
3. A lost hook is repaired by the sweep, and an append or apply that ends later too. Test: the sweep after a hook that fails.
4. The sweep never erases proposals on an entity that exists. Test: a proposed content state, a soft-deleted entity, an undo between two looks, a rename.
5. `forget-user` removes what one user proposed, and nothing of others. Test: the command.
6. Each erasure leaves one audit record without values. Test: the records after 1, 3 and 5.

7. ...

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the design lists the options)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A **Existing Solutions:** The alias hook that comments and
piles use, and the leader loop of the channel sweep.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
1. **Immediate:** a follower of the post-commit hook (`AliasRewriter`, fanned out in `internal/appbuild/piles.go`), including its optional `FaceMover`. `EntityDeleted` calls `EraseEntity`, `EntityRenamed` calls `RenameEntity`, `FaceMoved` calls the new `MoveFace`. `EntityDeleted` already means gone for good: a soft delete does not fire it, its final purge does. An error is logged; the sweep repairs it. Migrations work below the manager: they get the same follower through the seam that `CommentThreads` has today (`internal/datamigration/run.go`), for `drop_entities`, `rename_face` and `migrate_face`.
2. **Sweep:** runs in the leader loop of the channel sweep, at start and every 15 minutes. It pages through `StoredRefs`: the distinct entities and content states that changesets name, own creates left out. The entity side says in batches which are missing. Soft-deleted counts as present. Missing ones are looked at again a minute later, longer than the time limit of the hook, and only then erased. This covers crashes, other processes, and an append or an apply that ended late.
3. **No false erasure by the sweep:**
   - It uses the address that an op looks up (`End.Lookup`). A proposed new content state looks up its entity, not the state that is still to come.
   - A missing id goes first through `store.RetiredIDs`: a renamed one is renamed here, and then its successor is tested. An id that only changed in case is found by a new batch lookup of the live spelling.
   - The batch is checked again just before the erasure, without a lock on the changeset: a second connection under that lock can exhaust the pool.
4. **One content state:** `EraseEntity` takes an `entity.Ref` and matches on `End.Lookup`. The implicit face means the whole entity. A delete of one state erases the ops on it, and on relations from it. A relation's target is always the whole entity.
5. **Relations:** `EraseRelation(key)` for `relation-history-purge`. A plain delete of a relation keeps the copy until the changeset expires, like a changed property value: both entities still exist.
6. **`history-purge`** erases the proposals on the entity, also when the entity still exists, because an op does not say which version it copied. This is the one exception to "must not happen". The dry run says how many proposals lose their content. With `--commit` it does so also when no version matches, so it can be repeated after a failure.
7. **Erasing a person:** `rela proposals forget-user <user> [--org <id>]` calls `PurgeProposer` with `proposer.UserKeyOf`, like `rela acl forget-idp-roles`. Their name in a decision of a reviewer is out of scope.
8. **Tenant erase** drops the schema, and with it the proposals. A test pins that the tables are in the tenant's schema.

9. **Audit:** an erasure that changed something leaves one record with a new op: the entity, the number of changesets, and whether a delete, a purge, the sweep or `forget-user` did it. No values. The principal is the one on ctx; for the sweep a `system:*` principal. `forget-user` records like `rela acl forget-idp-roles`.

### Interfaces

Proposal store: `StoredRefs(ctx, after, limit)`, `EraseEntity(ctx, ref, now)
(int, error)`, `MoveFace(ctx, id, from, to, now)`, `EraseRelation(ctx, key, now)
(int, error)`. `changeset_refs` gets columns for the state and for "own", so a
sweep decodes no documents. The sweeper lives in `internal/proposals` with its
own small interfaces: which refs are missing, successors, live spelling. Their
implementations exist in the wiring of the channel sweep, except the spelling.

### Backends

Postgres is the one that counts. File and SQLite builds use the key-value
proposal store in one process: the same hook and the same sweep. File and memory
stores record no renames, so a rename whose hook was lost ends in an erasure
there.

### Rejected

- **A job per delete:** a job cannot be queued inside the transaction of the delete, has no delay, and a unique key can swallow the second run.
- **Triggers and an outbox table:** survive everything too, but add a second mechanism per database, and still need the sweep for a late append.
- **Inside the delete transaction:** holds the global write lock while it waits for changeset rows, and migrations would need their own wiring.

### Residual

- After a crash a copy can outlive its entity until the next sweep plus a minute. A tenant that is not loaded is swept when it is loaded again.
- Within the milliseconds between the last check and the erasure, an entity can come back.
- A freed id that a new entity takes before the sweep hides that the old one is gone. It needs a crash in that window. The ops then have a base that does not match, which a reviewer sees as a conflict.
- An apply that stored a create and crashed before it was recorded leaves an op that counts as the proposer's own until the changeset expires.
- A dropped property, a dropped relation type and a plain delete of a relation leave copied values until the changeset expires.
- Backups and WAL keep old bytes, as for entities.
- Ids or text inside other values (TKT-5YB6FEN).

**Files to modify:** `internal/proposals` with both backends and its conformance
suite, a migration, `internal/appbuild`, `internal/datamigration`,
`internal/store/pgstore` and `sqlitestore` (spelling lookup), `internal/cli`,
`internal/audit`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Ids and states come from the store or from an
operator on the command line. No new input from a proposer.

**Security-Sensitive Operations:**
- **At stake:** changesets copy entity content and ids. After a hard delete, a purge or an erasure the copies must go. A proposer who cannot read an entity must not learn that it was deleted (TKT-7RBD1HO).
- **Failures to survive:** a crash between the commit and the cleanup; a delete below the entity manager (migrations, schema GC); a delete by another process; an append or an apply that ends after the cleanup; a queue that lost its jobs.
- **Must not happen:** erasing proposals on an entity that still exists, such as one that is soft-deleted and can come back, or that is being renamed; erasing under the id of a new entity that took a freed id.
- **Actors:** anyone who may delete or rename. No new input from a proposer.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
- Through the production wiring, on file, SQLite and Postgres: delete, cascade with an owned entity, one content state, soft delete (kept), undo (kept), final purge, rename, conversion, migration `drop_entities`, history purge.
- Sweep: lost hook after a delete, a rename, a rename in case only and a moved content state; append and completion after the erasure; a proposed new content state, a soft-deleted entity and an undo between two looks are kept; cost: a fixed number of reads per batch and no decoded documents.
- A list test: every method of `AliasRewriter` and of its optional interfaces is handled.
- `history-purge` twice, with a failure in between.

**Edge Cases:** An erasure that runs twice, a rename followed by a delete, an id
that is used again.

**Negative Tests:** A lookup that fails erases nothing. `forget-user` without a
user is refused.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A wrong erasure cannot be undone: two looks, a third check just
before, and tests for each case. Effort: m.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** The command reference of the CLI and
`internal/proposals` package docs. TKT-5YB6FEN writes the guide.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** eight, linked to the ticket; all are in the design
above.
