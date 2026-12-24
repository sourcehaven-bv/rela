---
id: TKT-6Z1Q5OD
type: ticket
title: Group the top-level keys of the data-entry config type
kind: refactor
priority: low
effort: s
started: "2026-12-24"
completed: "2026-12-24"
status: done
---

## Description

`Config` in `internal/dataentryconfig` had 36 exported fields, 22 exported
methods and two plimsoll directives. Part of TKT-N0IKN9.

Its fields are now grouped by meaning in structs that are embedded inline, so
the keys in app.yaml stay the same. Five accessors moved to the group they read.
`TestInlineGroupsKeepKeys` pins the keys and their order.
