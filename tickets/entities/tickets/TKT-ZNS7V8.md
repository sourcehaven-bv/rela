---
id: TKT-ZNS7V8
type: ticket
title: Gate relation create and remove rules on every write path
kind: enhancement
priority: medium
effort: m
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

A role's `relations:` rules (`create: false`, `remove: false`, a failing
`when:`) hold in the web app only. MCP on rela-server, scheduled Lua, flow and
channel outputs, remote pulls, CalDAV memberships and `llm:` actions with
`apply: auto` add and remove edges the rules refuse. Reproduced over MCP HTTP.

The check moves into the entity manager's field-gated handle. Attachment writes,
which have the same row check on both surfaces, are split off.
