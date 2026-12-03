---
id: TKT-9D6X8OO
type: ticket
title: Live subscription shape for gantt charts
kind: enhancement
priority: medium
effort: s
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

A live subscription may name `/api/v1/_gantts/{name}`, with the keys the gantt
route reads (`root`, `q`, `filter[...]`, `world`). The hub replays it as the
subscriber like the other shapes and sends `live:changed` when the gated, folded
answer changes. Slice G1 of the server-driven UI parity plan.
