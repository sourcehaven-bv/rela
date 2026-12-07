---
id: TKT-LD8K3KC
type: ticket
title: Add the rela-deck server binary next to rela-server
kind: chore
priority: medium
effort: s
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

## Description

Phase 6, step 3a of DEC-QN21QLD (amendment of 2026-12-07). Add the `rela-deck`
server binary: the rela server with the web UI, under the product's name.
`cmd/rela-deck` calls `relaserver.Main` with the UI options `cmd/rela-server`
uses today. Releases build `rela-deck`, `rela-deck-postgres` and
`rela-deck-sqlite` and ship each in the archive that already carries the
matching `rela-server` binary, with the same embedded-SPA checks.

`rela-server` does not change in this step. Production deployments run
`rela-server` with the UI, so making it headless now would remove the UI from
them on the next release. Deployments switch to `rela-deck` first; TKT-ZKO3QA8
then makes `rela-server` headless.

Done when a release snapshot contains the three `rela-deck` binaries, each
embeds the SPA, and the release notes tell operators to switch.
