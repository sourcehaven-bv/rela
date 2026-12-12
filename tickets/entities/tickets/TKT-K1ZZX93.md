---
id: TKT-K1ZZX93
type: ticket
title: Extract the rela-deck repository with history
kind: chore
priority: medium
effort: l
started: "2026-12-11"
completed: "2026-12-12"
status: done
---

## Description

Phase 6, step 4 of DEC-QN21QLD (amendment of 2026-12-07). Extract the nested
data-entry module into its own repository, `rela-deck`, with `git filter-repo`
so its history is kept.

It takes `frontend/` (with `rela-components`), the data-entry Go module,
`cmd/rela-desktop`, `e2e/`, `internal/docscapture` and every UI ticket, which
moves to rela-deck's own tickets project. A ticket that spans both repos names
the other by id in its text.

rela-deck pins rela in `go.mod`. Local work across both repos uses a `go.work`
file. A bot bumps the pin to new pseudo-versions of rela develop.

Done when rela-deck builds, tests and releases on its own, and rela has no UI
code, UI tickets or UI e2e tests left.

rela code that imports the UI goes in the same change: `cmd/rela-server/ui.go`
(rela-server becomes headless; `rela-deck` is built in the new repository),
`internal/httpapi/golden_fixture_test.go` (its corpus drops the UI's own routes,
which rela-deck tests), and `internal/docscapture` with the capture subcommand
of `rela-docs`. The CI and release jobs for the UI binaries and the desktop app
move to rela-deck. The new repository needs its own release secrets (signing,
notarization, the Homebrew tap token); only an owner can set those.
