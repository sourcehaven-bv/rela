---
id: TKT-6VRU16Q
type: ticket
title: Move apiwire to pkg/apiwire
kind: chore
priority: medium
effort: s
started: "2026-12-01"
completed: "2026-12-01"
status: done
---

## Description

Phase 5, part 1 of moving the data-entry SPA into its own repository
(DEC-QN21QLD). Move the JSON wire DTOs from `internal/apiwire/v1` to
`pkg/apiwire/v1`, so a module outside rela can import them. Add a golden API
snapshot test over `pkg/**`, so any change to the public Go API, including a
change to an alias target, shows up in review.

## Acceptance

- `internal/apiwire/v1` is gone; every importer uses `pkg/apiwire/v1`.
- arch-lint, archplan and the frontend type references follow the move.
- A test compares a `go/types` API snapshot (built from `go list -export` data, with reachable named types) of each `pkg` package with a checked-in golden
file and fails on a difference.
