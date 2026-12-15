---
id: TKT-HXLGZB1
type: ticket
title: 'Retention periods: retention.yaml, history and audit retention jobs, and a report'
kind: enhancement
priority: medium
effort: xl
started: "2026-12-15"
status: planning
---

## Description

GitHub issue #405 asks for one coherent approach to retention periods for
everything rela stores. Today retention is spread over many subsystems. Some
periods are configurable, some are hardcoded, and two stores with business
content have no retention at all:

- Content history (entity and relation versions, pg and sqlite) is kept
forever, also after the entity is deleted. Only `rela history-purge` removes it,
by hand, per entity.
- The audit log is kept forever unless an operator runs
`rela audit prune --keep-days`. On fs there is no rela command at all.

The code cannot know what the data means, so the period is the operator's
judgment. rela's job is to make that judgment easy to state, see and enforce.

## Decisions taken in the discussion

1. Split stored data in two. **Business data** (entities, history, audit,
records, comments, channels, attachments, flow headers) needs an operator
decision. **Operational state** (jobs, command-file tokens, leases, claims,
caches, scheduler state, soft-delete undo window) stays hardcoded or
env-configured; it guards correctness, not policy. It is documented, not made
configurable.
2. Floors are the operator's. rela ships one floor: 1095 days for the audit log,
as today, with an explicit opt-out.
3. History cleanup is opt-in. Without configuration nothing changes, so an
upgrade never starts deleting history. `rela init` writes a commented example.
4. rela prunes the audit log itself with a built-in background job, not a Lua
schedule.
5. The periods live in a new `retention.yaml`. Per-type periods that already
exist (records, piles, flows, channels) stay in their own config.
6. `classification.yaml` stays descriptive and does not drive retention.

## Design

### `retention.yaml`

```yaml
history:
  superseded: 3y   # drop a version this long after a newer one in the same lifecycle replaced it
  deleted: 1y      # drop an ended lifecycle's rows this long after its delete row
audit:
  keep: 7y         # drop audit rows (sql) or day files (fs) older than this
```

- Every key is optional. An absent key means keep forever.
- Periods use the record retention syntax (`48h`, `90d`, `2w`, `5y`), whole
numbers, more than zero, same parser. `y` is 365 days; the docs say so and
recommend `d` for legal periods.
- `audit.keep` below 1095 days is refused unless the server runs with
`RELA_RETENTION_ALLOW_SHORT_AUDIT=1`. The opt-out is not in the file, so a repo
write alone cannot lower the floor (the CLI keeps `--allow-short-retention`).
- Loaded through `config.Loader`, and listed in `configRootFiles`, so a
database-carried sqlite config carries it too.
- A load error fails boot and `rela validate`. At runtime a broken file keeps
the last good config and logs an error, like `schedules.yaml`.
- A period shorter than the one last applied takes effect only after a 7-day
delay. The pending change is kept in `state.KV`, logged, and shown by the
report. A longer period applies at once. (Open: see questions.)
- The in-app Configure editor does not get this file: configedit is
default-locked per key and no key is added.

### Scheduling (both jobs)

- Both job kinds are registered at boot whatever the config; each run reads
the current config and does nothing when its keys are absent.
- An hourly ticker enqueues each kind with a fixed idempotency key, and one
enqueue happens at boot. A last-run marker in `state.KV` makes the job return
early when it ran less than 24 h ago, so restarts do not skip days.
- A run stops before the queue's 15-minute handler cap and re-enqueues itself
when a batch came back full.
- Tenant mode: one `retention.yaml` for all tenants (tenants share the project
directory). The job runs per open tenant against that tenant's schema, like
other tenant maintenance. Tenants that are not open do not run it. (Open: see
questions.)
- A run that fails the same way three times in a row logs at error level;
`ErrChainBroken` from the audit log logs at error level at once.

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

### Audit retention

- sql (pg, sqlite): calls `sqlaudit.Log.Prune` in a loop. `Prune` gets a seq
cap (for example 10 000 rows per call), so each call holds the chain lock
briefly instead of one unbounded transaction over a multi-year backlog. The
chain stays verifiable: each call moves the anchor.
- fs: deletes `.rela/audit/YYYY-MM-DD.jsonl` files whose day ends before the
cutoff. It opens the audit directory with `os.Root`, matches the exact filename
pattern, and `Lstat`s each file; anything else is left alone.
- `rela audit prune --keep-days` stays as the manual route, with the same
floor.

### `rela retention report`

- Prints every store from the inventory: its effective period, where it is set
(retention.yaml, schema, flows.yaml, realtime config, env, hardcoded), and how
it is enforced. Includes per-type periods for records, piles, flows and
channels, and any pending shortened period.
- `--dry-run-counts` adds how many history and audit rows the next run would
remove (pg and sqlite).
- Env-based values are read from the CLI's environment; the report says so,
because the server's environment can differ.
- Read-only; config values are not secret. `-o json` for automation.

### Not changed

- Attachments are deleted with their entity; version rows name no attachment.
Bucket cleanup stays `rela db blobs`.
- Records, piles, flows, channels, proposals, jobs and other operational state
keep their current settings and are documented in the report and guide.

### Docs

A `docs-project` guide "Retention" with the inventory table, `retention.yaml`,
the split between business data and operational state, and the note that audit
records also hold content.

## Threat model

| # | Threat | Mitigation |
|---|---|---|
| T1 | A typo or a too-short period deletes history or audit rows that had to be kept | Absent key means forever. Audit floor 1095d, opt-out only through server env. Shortening waits 7 days. Invalid file fails boot; a runtime break keeps the last good config. Report with dry-run counts. |
| T2 | Someone with repo write access shortens retention to erase evidence | Opt-out not in the file. 7-day delay for shortening, logged and in the report. Every run writes an audit record; the newest audit rows are never inside the cutoff. Configure cannot edit the file. |
| T3 | Audit pruning breaks the hash chain | Reuse `Prune` with a seq cap; each call anchors. `rela audit verify` passes after a capped multi-call prune (test). |
| T4 | History pruning deletes a live version, a tagged version, a lineage link, or merges lifecycles | Lifecycle rules above; newest row of every lifecycle, rename rows and tagged rows are kept; recreated ids untouched. Conformance tests per backend for delete-recreate, rename chains, id reuse, conversions with `prev_face`, tags. |
| T5 | A prune races a tag write, the sweep or a rename/delete capture | Each batch under `withVersionLock`; tag RESTRICT can no longer abort a batch mid-way. |
| T6 | A large first run locks or slows postgres, or makes the sweep re-hash everything | `superseded_at` with partial index, batches of 1000, no hash clear for non-latest rows, job queue with time cap. Load test on a large fixture. |
| T7 | Tenant mode prunes the wrong tenant | Run per open tenant against its own schema and store; shared config. Test with two tenants and different data. |
| T8 | The fs job deletes files outside the audit directory | `os.Root`, exact filename pattern, `Lstat`, no path from config. |
| T9 | Content leaks through the job's logs or audit record | Counts only. |
| T10 | `?as_of=` before the horizon answers wrongly | Refused with an error. |

Out of scope: legal hold, automatic deletion of live entities by age (flows and
scheduled scripts do that), retention per property or per classification class,
rewriting audit records.

## Acceptance criteria

- `retention.yaml` loads, validates, hot-reloads, survives a runtime break and
enforces the audit floor; shortening waits 7 days.
- History retention passes the lifecycle conformance tests on pg and sqlite,
including delete-recreate, renames, id reuse, conversions and tags.
- Audit retention prunes in capped calls on pg and sqlite, and day files on
fs; `rela audit verify` passes afterwards.
- Jobs run after restarts, per open tenant, and within the 15-minute cap.
- `?as_of=` before the horizon is refused.
- `rela retention report` lists every store, with dry-run counts.
- Docs guide published.
