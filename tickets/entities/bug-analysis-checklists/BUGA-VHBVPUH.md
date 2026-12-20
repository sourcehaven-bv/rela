---
id: BUGA-VHBVPUH
type: bug-analysis-checklist
title: 'Analysis: A postgres CLI process consumes and drops scheduler jobs'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Reproduction

- [x] A short-lived CLI can claim a scheduler job.

## Root Cause

- [x] A short-lived CLI can claim a scheduler job. The shared PostgreSQL queue starts workers during assembly. Ordinary commands do not install scheduler handlers. River snoozes unknown kinds but eventually cancels them. The CLI did not distinguish producers from worker hosts.

## Fix Planning

- [x] Make ordinary PostgreSQL CLI queues enqueue-only. Exercise a producer and a worker against one isolated schema.
