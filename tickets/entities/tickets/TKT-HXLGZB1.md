---
id: TKT-HXLGZB1
type: ticket
title: 'Retention periods: retention.yaml, audit retention job and a report'
kind: enhancement
priority: medium
effort: m
started: "2026-12-15"
status: backlog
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

This ticket covers `retention.yaml`, the scheduling shared by the retention
jobs, audit retention, `rela retention report` and the guide. History retention
is its own ticket, which depends on this one.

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

The history ticket adds the `history:` keys to this file.

### Scheduling (both jobs)

- Each retention job kind is registered at boot whatever the config; each run reads
the current config and does nothing when its keys are absent.
- An hourly ticker enqueues each kind with a fixed idempotency key, and one
enqueue happens at boot. A last-run marker in `state.KV` makes the job return
early when it ran less than 24 h ago, so restarts do not skip days.
- A run stops before the queue's 15-minute handler cap and re-enqueues itself
when a batch came back full.
- Each run ends by enqueuing its next run 24 hours later as a scheduled job.
`jobs.Job` gets a `RunAfter` field for this: River `ScheduledAt` on the durable
queue, a timer on the memory queue.
- Tenant mode: one `retention.yaml` for all tenants (tenants share the project
directory). The job runs per tenant against that tenant's schema. Tenants that
are not open are opened for maintenance by the existing tenant sweep
(`internal/tenant/sweep.go`): it already opens a tenant whose `river_job` table
holds a due scheduled job, so the scheduled next run is enough and no tenant
code changes. The sweep opens at most 2 tenants per minute, so up to about 2880
idle tenants per day get their daily run; more than that lags and the docs say
so.
- A run that fails the same way three times in a row logs at error level;
`ErrChainBroken` from the audit log logs at error level at once.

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
- `--dry-run-counts` adds how many audit rows the next run would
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
| T1 | A typo or a too-short period deletes audit rows that had to be kept | Absent key means forever. Floor 1095d, opt-out only through server env. Shortening waits 7 days. Invalid file fails boot; a runtime break keeps the last good config. Report with dry-run counts. |
| T2 | Someone with repo write access shortens retention to erase evidence | Opt-out not in the file. 7-day delay for shortening, logged and in the report. Every run writes an audit record; the newest rows are never inside the cutoff. Configure cannot edit the file. |
| T3 | Audit pruning breaks the hash chain | Reuse `Prune` with a seq cap; each call anchors. `rela audit verify` passes after a capped multi-call prune (test). |
| T5 | Two servers prune at once | Durable queue, fixed idempotency key; `Prune` takes the chain lock per call. |
| T7 | Tenant mode prunes the wrong tenant, or skips idle tenants | Run per tenant against its own schema; shared config; idle tenants opened by the sweep through the scheduled next run. Tests: two tenants with different data, and an evicted tenant pruned after the sweep opens it. |
| T8 | The fs job deletes files outside the audit directory | `os.Root`, exact filename pattern, `Lstat`, no path from config. |
| T9 | Content leaks through the job's logs or audit record | Counts only. |

Out of scope: history retention (own ticket), legal hold, rewriting audit
records, retention per classification class.

## Acceptance criteria

- `retention.yaml` loads, validates, hot-reloads, survives a runtime break and
enforces the audit floor; shortening waits 7 days.
- Audit retention prunes in capped calls on pg and sqlite, and day files on
fs; `rela audit verify` passes afterwards.
- The job runs after restarts, within the 15-minute cap, and per tenant,
including tenants that were evicted.
- `rela retention report` lists every store, with dry-run counts.
- Docs guide published.

## Scope of the retention report

Use the inventory in docs/architecture/retention.md (#405) to check coverage.
Distinguish stores the tenant job can prune from external copies that require
operator follow-up. For each store report the effective clock and cutoff or flag
a missing decision. Keep external disposal outside the audit job.
