---
id: TKT-4WP8O8J
type: ticket
title: Run the remote MCP wiring tests on postgres
kind: test
priority: medium
effort: s
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

Six test files test the wiring of the MCP server and have the build tag
`!postgres`: five in
`internal/dataentrywire` (`remote_mcp_*_test.go`) and `flows_test.go` in
`internal/mcpwire`. The five remote files check which read and write handles the remote server
gets, that a caller's field grants hold, and that a world decides which faces a
caller sees. Postgres is the backend for networked use, and these tests never
ran on it.

The only reason for the tag was the test setup, which passed no database URL.
This is a follow-up to BUG-TDQ7T2D. Its CI guard does not report these files,
because it does not look at tests that the postgres build leaves out.

## Scope

- One helper, `projectServices`, replaces five copies of the same setup and
passes `backendtest.DSN`.
- The tag is removed from the six files. CI's "wiring" part already runs both
packages whole.

Out of scope: the other test files that exclude postgres, mostly in
`internal/appbuild`, `internal/cli` and `pkg/relaserver`. Many write their
entities as markdown files, which the postgres and sqlite builds do not read.
Some
test the default build itself. Others use an in-memory store, or have a setup
that passes no database URL.

## Acceptance criteria

1. The tests in the six files run and pass on the postgres build.
2. They still pass on the default and sqlite builds.
