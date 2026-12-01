---
id: TKT-RW6JWNS
type: ticket
title: Add pkg/uihost and switch dataentry to it
kind: chore
priority: medium
effort: m
started: "2026-12-01"
completed: "2026-12-01"
status: done
---

## Description

Phase 5, part 2 of DEC-QN21QLD. Add `pkg/uihost` (the seam the web UI plugs
into) and `pkg/uihost/uiconf` (the data-entry.yaml types the UI reads), and
switch `internal/dataentry` and `internal/dataentry/uiconfig` to them, so their
non-test code imports no rela internal package except `pkg/**`.

## Acceptance

- `internal/dataentry` and `internal/dataentry/uiconfig` non-test files import
only `pkg/**`, the standard library and third-party modules.
- `Host.Files` is rooted at the project's `custom/` directory; a traversal
test refuses `..` and absolute paths.
- A UI API route (MountAPI) reached without a bound principal is refused with 401 and its handler does not run (`TestRouter_UIAPIRouteRefusedWithoutIdentity`).
- UI asset routes (Mount: `/static/`, `/_custom/`) are outside the JWT gate and the ACL; only the Host allowlist applies. They serve the SPA and operator files from `custom/`, never entity data, as before the move.
- `Host.Files` refuses a symlink out of the project (`TestCustomFiles_RefusesEscapingSymlink`).
- `SchemaSummary` carries what the settings page reads; a test pins it.
- Internal 500s from the UI go through `Host.InternalError`, rela's writer (identity faults
stay 401, detail stays in the log).
- The API snapshot covers both new packages.
