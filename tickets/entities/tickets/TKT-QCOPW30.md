---
id: TKT-QCOPW30
type: ticket
title: Apply field grants to attachment writes
kind: enhancement
priority: low
status: backlog
---

## Description

Attachment writes, on the data-entry API and over MCP, ask only for `update` on
the row. Decide whether a role whose `fields:` block leaves out the file
property may attach to it. Split off TKT-ZNS7V8.
