---
id: REV-BFMBDFO
type: review-checklist
title: 'Review: A postgres CLI process consumes and drops scheduler jobs'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Automated Checks

- [x] An isolated PostgreSQL instance passed queue handoff, concurrent close, tenant CLI, tenant profile and scheduler tests.

## Manual Review

- [x] River snoozes unhandled jobs but eventually cancels them. Producer mode avoids claiming them at all. The server still uses the normal worker constructor.
