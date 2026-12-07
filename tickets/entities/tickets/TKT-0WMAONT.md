---
id: TKT-0WMAONT
type: ticket
title: 'Command jobs: run a command in the background and follow it live'
kind: enhancement
priority: high
effort: m
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

## Description

A command's output streams only on the response of the request that runs it
(`/api/command/{id}`), so a server-built UI (FEAT-DRUYKUW) cannot show a run on
a page, follow it live, or come back to it. A first design ran jobs under
`context.Background()` with no deadline, kept output without an overall bound,
and copied the whole tail on every live replay.

Change: `/api/v1/_jobs` starts a command as a job (same authorizer and stdin as
the stream route), `GET /_jobs/{job}[?after=N]` reads the run so far (paged by
line number), `POST /_jobs/{job}/_cancel` interrupts it. A job runs under the
App's lifetime (stopping the App interrupts it) and at most 30 minutes; at most
4 run per identity and 32 in all; kept jobs are bounded per identity (8) and in
all (64), oldest finished first, and a finished job is kept 15 minutes. A job is
its starter's alone (uniform 404); jobs live in the process that started them.
`/_jobs/{job}` is a live path: the job's progress wakes its topic, learned from
the owner's own replay.

## Acceptance criteria

1. Only the starter reads, follows or cancels a job; others get 404.
2. A read with `after` returns only the lines after it.
3. Kept jobs are bounded per identity, oldest finished first; expired
finished jobs are dropped.
4. Stopping the App ends every job and refuses new ones; a job has a
deadline.
5. A job's progress frames its owner's live subscription only.
