---
id: TKT-ZKO3QA8
type: ticket
title: Make rela-server headless
kind: chore
priority: medium
effort: m
tags: blocked-upstream
started: "2026-12-11"
completed: "2026-12-11"
status: done
---

## Description

Phase 6, step 3b of DEC-QN21QLD (amendment of 2026-12-07). Once every deployment
runs `rela-deck` (added by TKT-LD8K3KC), make `rela-server` headless: drop
`cmd/rela-server/ui.go` and the `headless` build tag, remove the
`rela-server-headless-*` builds and archives (now the same as `rela-server`),
switch `just e2e`, the staging build and its SPA checks to `rela-deck`, and
invert the release checks so `rela-server*` must embed no SPA. The headless
import of `internal/dataentry/uiconfig` goes once no-UI builds accept
`ui.<name>` blocks (TKT-HTMV6G1).

Blocked on the deployment switch, which happens outside this repository.

Done when `rela-server` links no part of the UI module and the release checks
prove it.

Gates before this ticket starts:

- The deployment roles run `rela-deck*` for every host that serves the UI.
A grep of the deployment repository finds no `rela-server` that relies on the
UI.
- At least one release shipped `rela-deck` and the deprecation line that
`rela-server` logs at start when it serves the UI.
- The role chooses the binary per pinned version (or falls back to
`rela-server-postgres` when the archive has no `rela-deck-postgres`), so a
rollback to an older release still starts. Only `ExecStart` changes; the systemd
unit name, monitoring checks and log filters stay.

Keep the `rela-server-headless-*` archives one release after the flip and
announce their removal in the release notes.
