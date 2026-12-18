---
id: TKT-QCOPW30
type: ticket
title: Apply field grants to MCP attachment writes
kind: enhancement
priority: low
status: backlog
---

## Description

The data-entry API checks the file property’s `fields:` grant. MCP attachment
writes check only `update` on the row. Decide whether an MCP role whose
`fields:` block leaves out the file property may attach to it. Split off
TKT-ZNS7V8.
