---
id: TKT-70HC9I8
type: ticket
title: 'Rows: single-row ops on the Lua, MCP and CLI write surfaces'
kind: enhancement
priority: medium
effort: m
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

## Description

Expose row ops (insert, update, remove by row key) for `type: rows` properties
on Lua `rela.update_entity` (opts `rows`), the MCP `update_entity` tool (`rows`
argument) and `rela update --rows`. Each builds `entity.Patch.Rows` and calls
`PatchEntity`; `ErrRowOp` maps to a clear error. Follow-up to TKT-U0M2FS1.
