---
id: TKT-Z2CRDPM
type: ticket
title: Publish rela-client as an npm package
kind: chore
priority: medium
effort: s
status: backlog
---

## Description

Phase 6 of DEC-QN21QLD (amendment of 2026-12-07).
`frontend/packages/rela-client` is a typed client for the rela API, not for one
UI. It stays in rela and is published as an npm package, with its types
generated from `pkg/apiwire/v1` and OpenAPI, so rela-deck, rela-sail and custom
apps share it.

Done when a rela release publishes a versioned `rela-client` package and
rela-deck can depend on it.
