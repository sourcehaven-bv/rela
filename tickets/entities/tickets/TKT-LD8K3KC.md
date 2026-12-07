---
id: TKT-LD8K3KC
type: ticket
title: Headless rela-server by default and a rela-deck binary
kind: chore
priority: medium
effort: m
status: backlog
---

## Description

Phase 6, step 3 of DEC-QN21QLD (amendment of 2026-12-07). rela ships
`rela-server` headless by default (API only). The server with the UI becomes a
separate binary, `rela-deck`, whose `main` calls `relaserver.Main(ctx, os.Args,
relaserver.WithUI(dataentry.Build))`. The desktop app is renamed to Rela Deck.

Covers the release config, the Docker images, the install docs and a note in the
release notes about the binary rename.

Done when a release builds a headless `rela-server` and a `rela-deck` with the
UI, and the docs name both.
