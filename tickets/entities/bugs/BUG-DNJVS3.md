---
id: BUG-DNJVS3
type: bug
title: A postgres CLI process consumes and drops scheduler jobs
description: Every assembly starts the job queue with workers. On postgres the queue is shared, so a short-lived rela-postgres CLI command can claim a pending scheduler:run-task job. Its dispatcher has no handler for that kind (the scheduler registers only in rela-server and desktop) and marks the job processed, so the scheduled run is lost.
priority: high
why1: A short-lived CLI can claim a scheduler job.
why2: The shared PostgreSQL queue starts workers during assembly.
why3: Ordinary commands do not install scheduler handlers.
why4: River snoozes unknown kinds but eventually cancels them.
why5: The CLI did not distinguish producers from worker hosts.
prevention: Make ordinary PostgreSQL CLI queues enqueue-only. Exercise a producer and a worker against one isolated schema.
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

Found in the TKT-2Q4UFI design review: neoqqueue.go dispatch logs "no handler
registered for kind\, dropping" and returns nil. Fix direction: one-shot
assemblies get an enqueue-only queue (no workers)\, or the dispatcher leaves
unknown kinds for another node.
## MCP reload regression

Review of #605 found a second route to the same job loss (#621). Reloading the
schema rebuilt the PostgreSQL queue with workers enabled. The tenant MCP test
reproduced the claim before the fix. ForReassembly now retains producer mode
across reloads. TestTenantMCP_ReloadLeavesPendingJobsForScheduler checks that
the replacement assembly can enqueue a job without claiming it.
