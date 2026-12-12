---
id: TKT-1D3WNR8
type: ticket
title: Stale proposals and conflict resolution
kind: enhancement
priority: medium
effort: m
status: backlog
---

## Description

- Per property at accept: live equal to base applies, live equal to proposed is a no-op, anything else is a conflict the reviewer resolves (keep live, take proposed, edit).
- Body hunks relocate like comment suggestions and go stale when they cannot.
- A deleted target makes its ops stale; a rename is followed.
- The changeset page flags staleness when the base moves (change feed).
- Changesets expire after a configurable age.
