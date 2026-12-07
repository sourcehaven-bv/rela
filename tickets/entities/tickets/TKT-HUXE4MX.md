---
id: TKT-HUXE4MX
type: ticket
title: Build downstream UI repos on pkg/ and OpenAPI changes
kind: chore
priority: medium
effort: s
status: backlog
---

## Description

Phase 6 of DEC-QN21QLD (amendment of 2026-12-07). A rela PR that changes `pkg/`
or the OpenAPI spec builds every downstream UI repository (rela-deck now,
rela-sail later) against itself in CI, so a break in the public surface shows up
before merge.

Done when such a PR runs the rela-deck build and its contract tests against the
PR's rela commit.
