---
id: TKT-NTYQS4S
type: ticket
title: Rename internal/dataentry to internal/httpapi
kind: chore
priority: medium
effort: m
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Rename `internal/dataentry` to `internal/httpapi`. Most of the package is rela's
general HTTP API (`/api/v1`), which other frontends such as Atlas already
consume. The name "dataentry" ties that API to one SPA.

This is phase 1 of moving the data-entry SPA into its own repository. It is a
mechanical rename only:

- Move the package and its subpackages; update all imports.
- Update archguard allowlists, `.agents/rules` `paths:` globs, nested `AGENTS.md`, `.testcoverage.yml`, `.commentlint.yml`, justfile and CI paths that name the package.
- No URL, wire or behaviour change.

Later phases move the SPA-specific routes (nav, theme, dashboard, static) back
into a new `internal/dataentry` that depends on `httpapi`, never the reverse.

## Acceptance

- `go build ./...`, `just arch-lint`, `just lint`, tests and `tools/agentrules` pass.
- `grep -r internal/dataentry` finds no stale reference outside history.
