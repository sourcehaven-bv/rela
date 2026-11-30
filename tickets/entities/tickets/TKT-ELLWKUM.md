---
id: TKT-ELLWKUM
type: ticket
title: Run before-save hooks in the entitymanager write path
kind: enhancement
priority: medium
effort: l
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Run the before-save hook in `entitymanager` (RES-CMIRNKV, revised Option C). It
depends on the `hooks:` configuration ticket.

- **Where:** at the entry points CreateEntity, UpdateEntity, PatchEntity, the granted patch, and batch and import creates.
  - On update or patch, it runs after the merge. On create, it runs after template defaults and id minting.
  - It runs before computed properties, structural validation, triggers, `enforce: write`, transitions, `unique:` and the store Tx.
- **Outside any Tx:** assert `store.TxView(ctx)==nil` when the hook starts, and fail the write if a Tx is open (C3).
- **Cascade writes skip the hook:** trigger `set`, trigger `create` and script Mutator writes. Document them as system writes.
- **Result:** diff the hook's output against its input on the stored string forms. Build an `entity.Patch` from the difference:
  - a changed value is a set;
  - a value assigned nil is a unset;
  - a value that was never present stays absent.

The existing checks still refuse computed, roll-up, external-ref and file
properties (C7).
- **Concurrency:** the write carries the version the hook saw as `expectedVersion`. On a `VersionConflictError`, run the hook once more on a fresh read. If that also conflicts, return the conflict, which is a 409 (C6).
- **Errors:**
  - `error(msg)` maps to 422 `validation_failed` with error type `hook`.
  - A runtime error or a timeout maps to a generic 500. The details go to the server log only (C9).
- **Audit:** the write gets one record, labelled `hook:<name>` beside the caller. Keep the caller's own property names separate from the hook's changes (C8).

## Acceptance

- A test in the archguard style lists every Manager write method as hook-on or hook-off, each with a reason (copy, conversion, recreate, ApplyEntity, cascade) (C10).
- A test pins the TxView assertion.
- The postgres concurrency test shows a conflict causes exactly one rerun.
- Tests cover a normalised duplicate refused by `unique:` and an enum's case fixed before structural validation.
- The data-entry API returns 422 for a refusal and 500 for a timeout.
- Behaviour is the same on fs, sqlite and postgres.
