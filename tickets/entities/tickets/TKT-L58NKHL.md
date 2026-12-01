---
id: TKT-L58NKHL
type: ticket
title: Add pkg/relaserver and drop the Headless global
kind: chore
priority: medium
effort: l
started: "2026-12-01"
completed: "2026-12-01"
status: done
---

## Description

Phase 5, part 3a of DEC-QN21QLD. Move the rela-server program into
`pkg/relaserver` with `Main(ctx, args, ...Option) int` and `WithUI`, make
`cmd/rela-server` a thin main, and remove the `httpapi.Headless` build-tag
global: headless is the absence of `WithUI`. Add `pkg/relaapp` with `Open` and
`Project` for a networked server. An archguard test pins that `pkg/relaserver`
never calls `relaapp.OpenLocal`.

## Acceptance

- `cmd/rela-server` non-test code is a thin main over `relaserver.Main`.
- `pkg/relaserver` non-test code does not import `internal/dataentry`.
- `httpapi.Headless` is gone; a server without `WithUI` serves the API only and turns collab off.
- `relaapp` signatures name no store, acl, visibility, tracer, search, entitymanager or httpapi type.
- The API snapshot covers the new packages.
