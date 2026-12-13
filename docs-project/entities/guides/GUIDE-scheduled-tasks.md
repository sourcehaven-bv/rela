---
audience: intermediate
id: GUIDE-scheduled-tasks
order: 11
status: published
summary: Run Lua scripts on recurring schedules
title: Scheduled Tasks
type: guide
---

Rela includes a built-in task scheduler that runs Lua scripts on recurring schedules.
This lets you automate recurring work — reports, validation checks, data cleanup —
without depending on external cron or task scheduling infrastructure.

## Quick Start

### 1. Create a script

Create a Lua script in your project's `scripts/` directory:

```lua
-- scripts/daily-check.lua
local orphans = rela.list_entities("*", "status=draft")
local lines = {}
for _, e in ipairs(orphans) do
    table.insert(lines, "- " .. e.type .. "/" .. e.id .. ": " .. (e.properties.title or "(no title)"))
end
if #lines > 0 then
    local body = "## Draft Entities\n\n" .. table.concat(lines, "\n")
    rela.update_entity("REPORT-daily-check", {
        title = "Daily check: " .. #orphans .. " draft entities",
        status = "open",
    }, body)
end
```

### 2. Define a schedule

Create `schedules.yaml` in your project root:

```yaml
tasks:
  - name: daily-check
    script: daily-check.lua
    every: day
```

### 3. Start the scheduler

```bash
rela scheduler
```

The scheduler runs in the foreground, executing tasks as they become due.
Stop it with Ctrl+C or SIGTERM.

## Configuration

Schedules are defined in `schedules.yaml` in the project root. Each task has a name,
a script path (relative to `scripts/`), and a schedule.

To import an RSS, Atom or JSON Feed, declare it in `subscriptions.yaml` instead.
The scheduler polls each subscription as the task `subscription:<name>`; see
[Feed subscriptions](feed-subscriptions.md).

To pull from another rela, declare it in `remotes.yaml`. The scheduler pulls each
remote that has an `every` as the task `remote:<name>`; see
[Pulling from a remote](remote-sync.md).

```yaml
tasks:
  - name: daily-report
    script: reports/daily.lua
    every: day

  - name: weekly-review
    script: checks/weekly.lua
    every: friday

  - name: quick-check
    script: checks/orphans.lua
    every: 30m
```

A task may instead name a declarative mail template and expand it once per
recipient. `for_each` is available only on calendar schedules (`day`, `week`, or
a weekday), is bounded to 1,000 entities by default, and may set `limit` up to
10,000:

```yaml
tasks:
  - name: daily-digest
    template: overdue_digest
    every: day
    for_each:
      entity_type: person
      where: ["active = true"]
      limit: 1000
```

`script` and `template` are mutually exclusive. Template tasks require
`for_each`; `run_as` and `for_each` are mutually exclusive because every child
runs as its selected entity's current ACL principal. Expansion posts independent
bounded-retry child jobs and does not wait for their delivery.

A child has no JWT, so it would hold no `asserted_role_assignments` role. When
the IdP webhook stored roles for the user (see "Stored asserted roles" in
GUIDE-acl-security), the child carries them and they map through
`asserted_role_assignments` exactly as a JWT `roles` claim does. The child
reads them when it starts, so a revocation the webhook delivered applies to
the next child.

### Identity and what a task can read (`run_as`)

A scheduled task runs under an **identity**, and that identity decides what
its script may read. By default every task runs as `system:scheduler`, a
fixed identity that does not depend on which OS account started the
scheduler. `run_as` gives a task its own identity instead:

```yaml
tasks:
  - name: weekly-digest
    script: reports/digest.lua
    every: monday
    run_as: system:digest      # an identity, not a permission
```

**`run_as` grants nothing by itself.** Privileges come from `acl.yaml`, the
same place every other principal's do:

```yaml
# acl.yaml
roles:
  reporting:
    read: [ticket, project]
assignments:
  system:digest: reporting
```

With that pairing, `rela.get_entity` / `list_entities` / `search` /
`get_relations` and the trace bindings inside `digest.lua` return only what
the `reporting` role may see. Anything else is invisible to the script —
which is what bounds the data an AI-assisted or outbound-reporting job can
possibly include.

#### If your project has an `acl.yaml`, grant the scheduler

The default identity is subject to the same rule as any other: it reads
only what a role grants it. A project that has an `acl.yaml` but never
assigns `system:scheduler` a role has tasks that read **nothing** — and
because a gated read is indistinguishable from missing data, they fail
silently rather than erroring.

`rela migrate` adds the grant for you:

```yaml
# acl.yaml
roles:
  scheduler-system:
    read: ["*"]
assignments:
  system:scheduler: scheduler-system
```

Narrow `read:` to the types your jobs actually need, or give each job its
own `run_as` identity with a tighter role — the migration writes a
permissive default so existing jobs keep working, not because wide access
is recommended.

Projects with **no** `acl.yaml` need do nothing: with no policy there is no
access control, and scheduled tasks read the whole graph as they always
have.

Notes:

- **`system:` identities cannot be asserted over the API.** The grant above
  is reachable only by the scheduler process itself. rela reserves the whole
  `system:` namespace at the HTTP boundary: a proxy header, a
  `RELA_DATAENTRY_USER` value, or even a validly signed identity assertion
  naming `system:scheduler` is refused with a 403 and logged, so a wide
  `read: ["*"]` grant here cannot be borrowed by a web or MCP caller. `run_as`
  in this file is unaffected — it is operator-authored config, read
  in-process, and may name any `system:` identity you like.
- **An identity with no assignment reads nothing.** If `run_as` names a
  principal that `acl.yaml` never assigns a role, the task's reads come back
  empty. A typo produces a silently empty job, so check the identity against
  your assignments when a task stops finding data.
- **Both row- and field-level policy apply.** An entity your identity cannot
  read stays invisible, and `visible:` field policy redacts hidden property
  values on the entities it does return — a scheduled task sees the same
  redacted view a person with that identity sees in the UI. (In older releases,
  row access was enforced on this path but every property of a readable
  entity came through.)
- Writes are unaffected: they go through the normal ACL, exactly as before.

#### Connector identities (`integration:`)

A task that keeps rela in step with another system runs as
`integration:<name>`, for example `integration:basecamp`. The name after the
prefix is 1 to 63 lowercase letters, digits, `_` or `-`, the same rule as a
connection in `connections.yaml`, so one name identifies both the connector
and its token:

```yaml
tasks:
  - name: basecamp-pull
    script: basecamp.lua
    every: 5m
    run_as: integration:basecamp
    capabilities:
      http: true
      tokens: [basecamp]
```

Like `system:`, the `integration:` namespace is reserved: no web, MCP or API
caller can claim it, so the connector's role (which usually holds write
grants and `tag:sync`) is reachable only from this file and from
`flows.yaml` trigger scripts. `tokens: [basecamp]` lets the script fetch the
connection's access token with `rela.oauth.access_token`. See the Lua
scripting guide, "OAuth Tokens" and "Sync connectors", and
`examples/basecamp/` in the rela repository for a complete connector.

### Schedule Values

| Value        | Meaning                                                    |
| ------------ | ---------------------------------------------------------- |
| `day`        | Once per day — runs after local midnight                   |
| `monday`     | Once per week on Mondays (after midnight local time)       |
| `friday`     | Once per week on Fridays                                   |
| `week`       | Alias for `monday` — fires on Mondays, not ISO-week change |
| `30m`        | Every 30 minutes                                           |
| `2h`         | Every 2 hours                                              |
| `1h30m`      | Every 90 minutes (any valid Go duration)                   |
| `15`         | Every 15 minutes (bare number = minutes)                   |

All seven weekday names are supported: `monday`, `tuesday`, `wednesday`, `thursday`,
`friday`, `saturday`, `sunday`.

**Day and weekday schedules** check whether the calendar boundary has been crossed since
the last run. They don't fire at a specific clock time — they fire on the first scheduler
tick after the target day begins. This means "every friday" runs as soon as possible after
Friday midnight, regardless of when you start the scheduler.

**Interval schedules** fire when enough time has elapsed since the last run. A `30m` task
that last ran at 9:05 will next run at or after 9:35.

### Task Names

Each task must have a unique name. The name is used to track execution state — if you
rename a task, it will be treated as a new task and execute immediately on next startup.

### Script Paths

Script paths are relative to the `scripts/` directory. Subdirectories are supported:

```yaml
tasks:
  - name: daily-report
    script: reports/daily.lua       # scripts/reports/daily.lua
  - name: cleanup
    script: maintenance/cleanup.lua # scripts/maintenance/cleanup.lua
```

## Execution Model

### Config changes

The scheduler reads `schedules.yaml`, `subscriptions.yaml` and `remotes.yaml` again
every minute.
An edit takes effect without a restart: a new task runs when it is due, and a
removed task gets no new runs. A script run that is already queued still
finishes, because it carries its script. A queued subscription poll, remote pull or
`for_each` run of a removed or renamed task fails as not configured, and counts as one
failure. A `for_each` run that is in progress uses the new settings for the
subjects that have not run yet.

If a file no longer loads, the scheduler keeps the tasks that file declared and
logs the error once. It logs again when the file loads. A broken
`subscriptions.yaml` or `remotes.yaml` does not hold back an edit to
`schedules.yaml`. Run-state is
not pruned while a file fails to load.

With several nodes, each reads its own files, so for up to a minute nodes can
disagree. A run another node queued for a task this node does not know yet
fails and is retried. An editor that saves a file in two steps can be read
halfway; save by renaming a complete file when that matters.

`rela scheduler` refuses to start with no tasks, but keeps running if a reload
removes them all.

### Sequential Execution

Tasks execute **sequentially** in the order they appear in `schedules.yaml`. If you have
three tasks due at the same time, they run one after another — never in parallel. This
means:

- No race conditions between scripts modifying the same entities
- Predictable resource usage
- Simple mental model — each script sees the results of the previous one

### Workspace Sync

Before each task execution, the scheduler syncs the workspace from disk. This ensures
scripts always see the latest entities and relations, even if files were modified externally
(by another tool, a git pull, or the data entry app).

### Script Capabilities

Scheduled scripts have the same bindings as `rela script`. Outbound HTTP,
AI, mail, secrets, OAuth tokens and file writing are granted per task with a
`capabilities:` block (see the Lua scripting guide, "Capabilities"):

- **Entity CRUD**: `rela.create_entity()`, `rela.update_entity()`, `rela.delete_entity()`
- **Graph queries**: `rela.list_entities()`, `rela.get_relations()`, `rela.trace_from()`, `rela.trace_to()`
- **AI access**: `ai.chat()`, `ai.complete()` (requires `.rela/ai.yaml` and `ai: true`)
- **OAuth tokens**: `rela.oauth.access_token()` (requires `tokens: [name]`)
- **Output**: `rela.output()` (logged to stderr)
- **File writing**: `rela.write_file()` (to the output directory)

See the [Lua Scripting guide](lua-scripting.md) for the full API reference.

### Proposal mode (`writes`)

A task with `writes: propose` reads as usual but changes nothing in rela. Each
write in its script fails with an error that names the mode. The default is
`writes: live`.

```yaml
tasks:
  - name: suggest-labels
    script: suggest-labels.lua
    every: day
    writes: propose
```

- `writes: propose` needs a `script:`. A template or capture task only writes,
  so the configuration is refused.
- `writes: propose` cannot be combined with `for_each`, and the configuration is
  refused. When a client baseline puts one subject of a live `for_each` task in
  proposal mode, the script does not run for that subject and the run fails.
- A queued run uses the stricter of two modes: the one it was queued with and
  the one the task has now. Switching a task to `propose` therefore also covers
  runs that are already queued.
- `http`, `mail`, `ai` and `rela.oauth` still act at once. `rela acl audit`
  lists the proposing tasks and which of them may act outside rela.

rela does not yet store the refused write as a proposal. See
[Proposal mode](acl-security.md#proposal-mode-writes-propose).

## Missed Run Detection

The scheduler records the last successful run time for each task in its run
state (see [Run State](#run-state)). On startup, it checks whether any tasks
missed their scheduled window while the scheduler was not running.

**Example**: You have a daily task. The scheduler was stopped on Monday evening and
restarted on Wednesday morning. On startup, the scheduler detects that Tuesday's run
was missed and executes the task immediately before entering the normal schedule loop.

This applies to all schedule types:

- **Day tasks**: missed if the day changed since the last run
- **Weekday tasks**: missed if the target weekday has occurred since the last run
- **Interval tasks**: missed if more than the interval has elapsed

### First Run

When a task has no recorded history (new task or fresh project), it executes immediately
on startup.

### Run State

Each tick, the scheduler queues every due task as a **run** on the
background-job queue and moves on. It never waits for a run to finish. A worker
executes the run and records its outcome in the run state, so a slow or lost
job cannot block other tasks.

A run moves through these statuses:

| Status      | Meaning                                                  |
| ----------- | -------------------------------------------------------- |
| `queued`    | Created and handed to the queue; no worker has taken it. |
| `running`   | A worker claimed it.                                     |
| `succeeded` | It finished without error.                               |
| `failed`    | It finished with an error; the retry ladder advances.    |
| `abandoned` | Its lease expired before it finished; counted as failed. |

A task has at most one active (`queued` or `running`) run. A task that is due
while its previous run is still active is skipped for that tick, which also
stops a slow task from piling up work.

Every active run carries a **lease**: 30 minutes while queued and 20 minutes
once running. A `for_each` run extends its lease each time a subject starts.
If the lease expires, for example because the process running the job died, the
next tick marks the run `abandoned` and the task retries on the ladder.

Where the run state lives depends on the build:

- **Filesystem, SQLite and desktop builds**: `.rela/scheduler-run-state.json`,
  which is gitignored. If you delete it, all tasks run on the next startup.
- **PostgreSQL build**: the `scheduler_tasks`, `scheduler_runs` and
  `scheduler_run_children` tables in the tenant's schema. Every node sees the
  same runs, so several nodes can run the scheduler safely.

An older `.rela/scheduler-state.json` is imported on first start and then
deleted. Runs that ended more than 14 days ago are pruned, or twice the longest
task period ago if that is longer.

On the filesystem and desktop builds, the job queue is in memory. If the process
exits while a run is queued or running, that job is gone, and the task waits
for the lease to expire before it retries. On the PostgreSQL build the queue is
durable, so a job left by a crashed node is picked up by another.

## Deployment

### Running as a Service

The scheduler is designed to run as a long-lived process. Common deployment options:

**systemd (Linux):**

```ini
[Unit]
Description=Rela Scheduler
After=network.target

[Service]
Type=simple
WorkingDirectory=/path/to/project
ExecStart=/usr/local/bin/rela scheduler
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

**launchd (macOS):**

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>dev.rela.scheduler</string>
    <key>ProgramArguments</key>
    <array>
        <string>/usr/local/bin/rela</string>
        <string>scheduler</string>
    </array>
    <key>WorkingDirectory</key>
    <string>/path/to/project</string>
    <key>KeepAlive</key>
    <true/>
</dict>
</plist>
```

### Graceful Shutdown

The scheduler responds to SIGINT (Ctrl+C) and SIGTERM. On receiving a signal, it:

1. Stops checking for new due tasks
2. Stops the job queue, which gives running jobs time to finish
3. Exits cleanly

A run cut off by shutdown is recorded as `failed` and retried on the ladder. A
run still queued at shutdown is marked `abandoned` once its lease expires.

### Logging

All task activity is logged to stderr with structured fields:

```text
level=INFO msg="scheduled task" task=daily-check every=day script=daily-check.lua
level=INFO msg="scheduler started" tasks=1 node=web-1:4182
level=INFO msg="run queued" task=daily-check run_id=5f0c... reason="first run"
level=INFO msg="run started" task=daily-check run_id=5f0c... node=web-1:4182 attempt=1 queue_wait=12ms
level=INFO msg="run finished" task=daily-check run_id=5f0c... status=succeeded duration=45ms
```

Every line about a run carries its `run_id`, so you can follow one run from
queue to outcome, across nodes. `queue_wait` is how long the run waited for a
worker; a growing value means the workers cannot keep up.

Failed runs are logged with the error message, at WARN for the first few
consecutive failures and escalating to ERROR once retries are clearly not
helping. The scheduler continues running: a failed task does not stop other
tasks from executing.

These lines point at a problem:

| Message                                                | Level | Meaning                                                                                     |
| ------------------------------------------------------ | ----- | ------------------------------------------------------------------------------------------- |
| `run abandoned`                                        | ERROR | The run's lease expired before it finished; the worker probably died. The task retries.     |
| `task due but its previous run is still active, skipping` | INFO  | The previous run has not finished. Frequent lines mean the task is slower than its interval. |
| `duplicate delivery skipped, run is no longer queued`  | WARN  | The queue delivered a job twice; the second copy did nothing.                               |
| `late result discarded, run had already ended`         | WARN  | A run failed after it was already marked abandoned; the abandonment already counted it.     |
| `late success recorded, run had already been abandoned` | WARN  | A run succeeded after it was marked abandoned. The task counts as run, so it does not repeat. |
| `child skipped, subject already settled or its run has ended` | WARN | A `for_each` subject was delivered again, or its run was replaced by a retry. It did not run twice. |
| `could not create run` / `could not record run outcome` | ERROR | The run state could not be written, usually a database problem.                             |

## Failure Handling and Retries

When a task fails, it is retried on a fixed backoff ladder:

```text
5m → 10m → 20m → 40m → 80m → every 2h
```

Each consecutive failure moves one rung down; once the ladder reaches 2 hours it
stays there, retrying every 2 hours until the task succeeds.

**While a task is failing, the ladder replaces its schedule.** The task fires
only on retry steps, never on its normal cadence. This means the ladder is the
same for every schedule, but its effect differs:

- A **daily** task that fails at 09:00 retries at 09:05, 09:15, 09:35, 10:15,
  11:35, then every 2 hours — recovering from an intermittent failure without
  waiting a full day.
- A **`5m`** task that fails **slows down** to the same ladder instead of
  hammering every 5 minutes while it is broken.

A successful run is the only thing that resets the ladder. Elapsed scheduled
slots do not: for a short-interval task a slot passes faster than the ladder
climbs, so resetting on slots would prevent it from ever backing off.

Note that a retry *is* the run for that period, not an extra one. A daily task
that fails at 09:00 and succeeds on the 11:35 retry has run for that day, and
will not run again until the next day — so a recovered run can land some hours
after its nominal slot.

Retry state is kept in the run state alongside the last-run timestamps, so a
task mid-backoff keeps its position across a scheduler restart.

```text
level=WARN msg="run finished" task=daily-check run_id=... status=failed duration=4ms \
  failures=1 retry_at=2026-08-13T23:12:04+02:00 error="..."
level=INFO msg="run queued" task=daily-check run_id=... reason=retry
level=ERROR msg="run finished" task=daily-check run_id=... status=failed duration=4ms \
  failures=4 retry_at=2026-08-14T00:15:00+02:00 error="..."
```

If the scheduler finds a retry time further out than the 2-hour maximum — a
symptom of a clock jump or a hand-edited state file — it logs a WARN and retries
immediately rather than leaving the task stuck indefinitely.

## Examples

### Daily Orphan Report

```yaml
# schedules.yaml
tasks:
  - name: orphan-check
    script: checks/orphans.lua
    every: day
```

```lua
-- scripts/checks/orphans.lua
local entities = rela.list_entities()
local lines = {}
for _, e in ipairs(entities) do
    -- Note the table: get_relations takes an options table, not a bare id.
    -- rela.get_relations(e.id) ignores the argument and returns EVERY
    -- relation, so `#rels == 0` would never fire and the check would
    -- silently pass forever.
    local rels = rela.get_relations({ from = e.id })
    if #rels == 0 then
        table.insert(lines, "- **" .. e.id .. "**: " .. (e.properties.title or "(no title)"))
    end
end

local body = "## Orphan Report\n\n"
if #lines > 0 then
    body = body .. "Found " .. #lines .. " unlinked entities:\n\n" .. table.concat(lines, "\n")
else
    body = body .. "No orphaned entities found."
end

rela.update_entity("REPORT-orphans", {
    title = "Orphan report: " .. #lines .. " unlinked",
    status = #lines > 0 and "open" or "closed",
}, body)
```

### Periodic Status Summary

```yaml
tasks:
  - name: status-summary
    script: reports/status.lua
    every: 4h
```

```lua
-- scripts/reports/status.lua
local types = {"requirement", "decision", "ticket"}
local lines = {}
for _, t in ipairs(types) do
    local all = rela.list_entities(t)
    table.insert(lines, "- **" .. t .. "**: " .. #all .. " entities")
end

rela.update_entity("REPORT-status", {
    title = "Status summary",
    date = os.date("%Y-%m-%d"),
}, "## Status Summary\n\n" .. table.concat(lines, "\n"))
```

### Weekly Traceability Check

```yaml
tasks:
  - name: trace-check
    script: checks/traceability.lua
    every: week
```

```lua
-- scripts/checks/traceability.lua
local reqs = rela.list_entities("requirement")
local gaps = {}
for _, req in ipairs(reqs) do
    local traces = rela.trace_from(req.id, "implements")
    if #traces == 0 then
        table.insert(gaps, "- **" .. req.id .. "**: " .. (req.properties.title or ""))
    end
end

local body = "## Traceability Gaps\n\n"
if #gaps > 0 then
    body = body .. #gaps .. " requirements without implementations:\n\n" .. table.concat(gaps, "\n")
else
    body = body .. "All requirements have implementations."
end

rela.update_entity("REPORT-traceability", {
    title = "Traceability: " .. #gaps .. " gaps",
    status = #gaps > 0 and "open" or "closed",
}, body)
```

### Capturing a Metric for Trend Charts

rela computes roll-ups when they are read and never stores them, so it has
no history of a value such as "control coverage". To chart a trend, let a
scheduled task compute the value and store it as a [record](records.md),
one row per run. A line card on the dashboard then reads the stored series
(see "Trend charts" in [Records](records.md)).

The pattern has three parts:

- a `metric` entity per series, which owns the rows;
- a record type `measurement` on `metric`;
- a scheduled task with its own `run_as` identity that computes the value
  and appends one row.

```yaml
# schema.yaml
entities:
  metric:
    label: Metric
    id_type: manual
    properties:
      title: {type: string}
records:
  measurement:
    owner: metric
    fields:
      value: {type: decimal, scale: 1, required: true}
```

```yaml
# schedules.yaml
tasks:
  - name: control-coverage
    script: metrics/control_coverage.lua
    every: monday
    run_as: system:metrics
```

```lua
-- scripts/metrics/control_coverage.lua
local controls = rela.list_entities("control")
if #controls >= 2000 then
  error("control coverage: the list stopped at 2000 rows; narrow the filter")
end
local covered = 0
for _, c in ipairs(controls) do
  if c.properties.status == "implemented" then
    covered = covered + 1
  end
end
local pct = 0
if #controls > 0 then
  pct = covered * 100 / #controls
end
local _, err = rela.append_records("measurement", {
  { owner = "MET-control-coverage", fields = { value = string.format("%.1f", pct) } },
})
if err then
  error("control coverage not stored: " .. err)
end
```

`rela.list_entities` returns at most 2000 rows (see "Reads are bounded" in
the Lua scripting guide). The script stops with an error at that limit, so a
cut-off list never stores a wrong figure. For a larger type, count with a
narrower filter per run, or split the metric.

**The value is computed with what `run_as` can read, and stored where
anyone who reads the metric entity can read it.** A row's read access
follows its owner, not the task that wrote it. If `system:metrics` reads
every control, but a reader of `MET-control-coverage` may see only some of
them, that reader learns a figure about controls they cannot see. The task
folds before the reader's gate applies, which is the disclosure the
"aggregates gate before they fold" rule exists to prevent. rela does not
check this for you. So give the metric entity a read rule no wider than
what `run_as` can see, as you would for an elevated document or a digest
that a task sends:

```yaml
# acl.yaml
roles:
  metrics-capture:          # the task: reads controls, appends to metrics
    read: [control, metric]
    update: [metric]
  management:               # may see every control, so may see the metric
    read: [control, metric]
assignments:
  system:metrics: metrics-capture
```

A role that reads only some controls, for example through a row rule, gets
no `read` on `metric`. Check broad grants too: a role with `read: ["*"]`
reads `metric` as well, even though no rule names it.

Stored rows keep the access of their owner, not the access the source data
had when they were written. If you later narrow who may read the controls,
readers of the metric still see every past value. Only a narrower read rule
on the metric entity takes them away, and it then hides the whole history.

The task needs `update` on the metric entity, because appending a record
needs update access on every face of its owner. It does not need `create`:
create the metric entities once, by hand or in a migration.

Give each metric its own `run_as` identity when the metrics read different
data. One wide identity for every metric makes every stored value as
sensitive as the widest of them.

#### Capturing a dashboard card without a script

When the value is already a card on a dashboard, a `capture:` task stores
it without Lua. Each run computes the card as `run_as` and appends one row:

```yaml
# schedules.yaml
tasks:
  - name: control-coverage
    every: monday
    run_as: system:metrics
    capture:
      dashboard: default        # or a name under dashboards:; default if omitted
      card: Control coverage    # the card's title, unique on that dashboard
      record: measurement
      owner: MET-control-coverage
      field: value
```

A task has exactly one of `script:`, `template:` or `capture:`. The rules:

- **Which cards.** The card needs a `list:` and one of the displays
  `count`, `ratio`, `sum`, `avg`, `min` or `max`. A ratio stores the matched
  rows as a percentage. Query cards, cards on an entity dashboard, and
  displays without one figure (breakdown, table, matrix, line) are refused.
- **The record type.** The field must be an `integer` or `decimal` field,
  the type must not be a ledger, and no other field may be required. rela
  checks the record type and field when it loads `schedules.yaml`. The
  dashboard and card are found when the task runs, so a renamed card makes
  each run fail until you update the task.
- **Rounding.** The figure is computed exactly and rounded once, to a whole
  number for an integer field and to the field's `scale` (2 if unset) for a
  decimal. Halves round away from zero.
- **`run_as` is required,** and may not be the shared `system:scheduler`.
  The task takes no capabilities. The figure
  counts only the rows `run_as` reads. A `sum`, `avg`, `min` or `max` over a
  property that `visible:` hides from `run_as` on some row fails the run
  instead of storing a figure over fewer rows than the card. So does a value
  that is not a number, a fold where no row has a value, and a ratio over no
  rows. A card's `permission:` is not consulted; it only hides the card on
  the dashboard.
- **Who can read the result.** The stored figure is computed for `run_as`
  and readable by every reader of the owner, exactly as with a script. Give
  the owner a read rule no wider than what `run_as` can read (see above).
- **Configure.** The Configure space refuses to change a card that a capture
  task stores, its list, or the schema it reads (see "What cannot be edited
  in the app" in the data-entry guide). Change such a card in the files.
- **Time.** The row's time is the instant the card was read.
- **Retries.** A failed run stores nothing and enters the normal retry
  ladder. If the row was stored but the run's outcome was lost, the retry can
  store a second row for the same figure.
- **Where it runs.** Only `rela-server` and `rela-desktop` compute dashboard
  cards. `rela scheduler` refuses to start when `schedules.yaml` has a
  capture task. A capture task added while it runs is left out with a
  warning, and the next start is refused.

## Audit log

Every write a scheduled task performs (via `rela.create_entity`,
`rela.update_entity`, etc.) is recorded in
`.rela/audit/YYYY-MM-DD.jsonl` with `principal.tool: "scheduler"` and
`triggered_by: "schedule:<task-name>"`. This makes it easy to filter
the audit log for scheduler-driven changes. Record appends through
`rela.append_records` are not in the audit log; each row stores who
appended it (see [Records](records.md)). To list the scheduler's writes:

```bash
cat .rela/audit/*.jsonl | jq 'select(.triggered_by == "schedule:traceability-report")'
```

`principal.user` is the task's identity: `system:scheduler` by default, or
its `run_as` value. Earlier versions recorded the OS account that started
the scheduler, so records written before the upgrade carry that instead —
worth knowing when reading back across the change.

See [audit-log.md](audit-log.md) for the full record schema.
