---
id: TKT-5OEBSQS
type: ticket
title: 'History retention: prune version rows per lifecycle'
kind: enhancement
priority: medium
effort: l
status: backlog
---

## Description

Content history (entity and relation versions, pg and sqlite) is kept forever,
also after the entity is deleted. Only `rela history-purge` removes it, by hand,
per entity. This ticket adds opt-in history retention to `retention.yaml`. It
depends on the ticket that adds `retention.yaml`, the shared job scheduling and
the report (GitHub issue #405).

## Config

```yaml
history:
  superseded: 3y   # drop a version this long after a newer one in the same lifecycle replaced it
  deleted: 1y      # drop an ended lifecycle's rows this long after its delete row
```

Both keys are optional; absent means keep forever. Same period syntax, the same
7-day delay for a shortened period, and the same scheduling as the audit job. No
floor: the operator owns the period. fs and memory: not applicable, fs history
is git.

## Design

### History retention (pg and sqlite)

History has no stored lineage key: `pgstore/version.go` rebuilds lineage with a
recursive CTE over rename rows. Retention therefore works on **lifecycles** of
one `(entity_id, face)` coordinate, bounded by delete rows and rename fences:

- A lifecycle ends at a `delete` row or at a `rename` row that moved the
coordinate away (the predecessor side of a rename).
- `deleted`: removes all rows of an ended lifecycle whose terminal delete row
is older than the period, and only when no newer lifecycle on any other
coordinate links back to it through a rename. A recreated id starts a new
lifecycle and is never touched by an old delete.
- `superseded`: within one lifecycle, removes a row when the next row of the
same lifecycle was stamped before the cutoff. The newest row of every lifecycle
is kept, and so is every rename row (they are fences for reused ids, also under
`prev_id`/`prev_face`). A delete row is removed only by the `deleted` rule.
- Rows a version tag points at are kept (tags restrict deletion,
`ON DELETE RESTRICT`). Skips are counted, not errors.
- Time is `content_at`, falling back to `created_at`, the same clock as
`?as_of=` reads.
- Schema: a `superseded_at` column, stamped on the previous row of the same
coordinate by the existing AFTER INSERT trigger, with a partial index `WHERE
superseded_at IS NOT NULL`. A data migration backfills it in batches. The
version-changed trigger skips clearing the live row's `content_hash` when the
deleted version row is not the newest, so a retention run does not make the
sweep re-hash every live entity.
- Each batch (at most 1000 rows) runs in its own short transaction under
`withVersionLock`, the lock purge, sweep and tag writes share. The delete is one
SQL statement per batch inside the store, through a new `store.VersionRetention`
capability next to `store.VersionPurger`.
- Relation versions are keyed by `rel_record_id`, which already is a lineage
key; the same two rules apply per record id. Tags do not exist for them.
- `?as_of=` reads before the retention horizon (the oldest cutoff applied, kept
in `state.KV`) are refused with a clear error instead of answering "did not
exist".
- When `deleted` removes a lifecycle, the job also does what
`rela history-purge` does after a purge: it drops remote-sync copies and the
job-state keys of pending `on.deleted` jobs, and calls `proposals.PurgeEntity`.
- What it does not erase: audit records keep `Before`/`After` values for
`audit.keep`. The docs and the report state that the effective retention of
content is the longest of `history.deleted` and `audit.keep`.
- One audit record per run (`op=retention-history`, counts only, never ids or
content) under a `system:retention` principal.
- fs and memory: not applicable. fs history is git, which the operator owns.

## Threat model

| # | Threat | Mitigation |
|---|---|---|
| T1 | A typo or a too-short period deletes history that had to be kept | Absent key means forever; shortening waits 7 days; report with dry-run counts. |
| T4 | Pruning deletes a live version, a tagged version, a lineage link, or merges lifecycles | Lifecycle rules; newest row of every lifecycle, rename rows and tagged rows are kept; recreated ids untouched. Conformance tests per backend for delete-recreate, rename chains, id reuse, conversions with `prev_face`, tags. |
| T5 | A prune races a tag write, the sweep or a rename/delete capture | Each batch under `withVersionLock`. |
| T6 | A large first run slows postgres or makes the sweep re-hash everything | `superseded_at` with partial index, batches of 1000, no hash clear for non-latest rows, job queue with time cap. Load test on a large fixture. |
| T9 | Content leaks through logs or the audit record | Counts only. |
| T10 | `?as_of=` before the horizon answers wrongly | Refused with an error. |

Out of scope: legal hold, rewriting audit records (they keep `Before`/`After`
for `audit.keep`).

## Acceptance criteria

- Lifecycle conformance tests pass on pg and sqlite: delete-recreate, renames,
id reuse, conversions, tags, relation versions.
- The migration adds and backfills `superseded_at` in batches; a retention run
does not trigger a full re-hash by the sweep.
- `?as_of=` before the horizon is refused.
- Deleting a lifecycle also clears remote copies, pending `on.deleted` job
state and proposals, like `rela history-purge`.
- The report shows history periods and dry-run counts.
