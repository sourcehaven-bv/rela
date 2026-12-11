---
id: TKT-HYOX0GZ
type: ticket
title: Split rela-docs' browser capture from its scratch site
kind: chore
priority: medium
effort: m
started: "2026-12-11"
completed: "2026-12-11"
status: done
---

## Description

Step 1 of TKT-K1ZZX93. Split rela-docs so its browser capture can move to
rela-deck while the docs build stays in rela.

- `pkg/doccapture` is the contract: `Shot`, `Annotation`, `RoleHeader`,
`RegionNames` and the `Capturer` interface a UI's browser implements.
- `pkg/reladocs` is the rela-docs program (`Main` with `WithUI`,
`WithCapturer`, `WithVersion`). `cmd/rela-docs` only chooses what to link.
- `internal/docssite` (rela side) stands up the scratch site and the api{}
client. It mounts a UI through `uihost.Builder`; with none, screenshot{} and
page{} fail with the reason.
- `internal/docscapture` (UI module) drives Chrome against a base URL. It
owns the region selectors and the embedded-SPA check, and imports rela only
through `pkg/`.

## Acceptance criteria

- rela-docs builds manuals as before, with screenshots.
- `internal/docscapture` passes TestUIModuleImportsOnlyPkg.
- No behavior change for manuals.
