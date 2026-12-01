---
id: TKT-IWE50Q0
type: ticket
title: Move SPA shell into internal/dataentry
kind: chore
priority: medium
effort: m
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Phase 2 of moving the data-entry SPA into its own repository. It follows
TKT-NTYQS4S, which renamed `internal/dataentry` to `internal/httpapi`.

Create a new package `internal/dataentry` that holds the SPA shell and its
static serving: the embedded `static/` build, the `<rela-editor>` bundle,
`StaticShell`/`ShellBoot`, the custom CSS/JS injection and `/_custom/`, and the
SPA root handler. `internal/httpapi` accepts the UI as an injected router option
and falls back to the headless root when none is given. The CalDAV `/` fallback
uses the same injected handler. The collab build id comes from the wiring.

`dataentry` depends on `httpapi`; `httpapi` must not import `dataentry`. An
arch-lint rule pins that.

No URL, wire or behaviour change. A full build serves what it served before; a
headless build stays API-only.
