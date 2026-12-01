---
id: TKT-PLCGOKJ
type: ticket
title: Markdown fields in declarative webhooks
kind: enhancement
priority: medium
effort: s
started: "2026-12-01"
completed: "2026-12-01"
status: done
---

## Description

A webhook can list body fields under `markdown:`. Such a field keeps its line
breaks in `create_if_missing.content`, so an incoming mail converted to markdown
stays readable. The config load refuses a markdown reference anywhere else, as
for feed subscriptions.
