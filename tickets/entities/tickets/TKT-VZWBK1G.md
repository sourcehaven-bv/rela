---
id: TKT-VZWBK1G
type: ticket
title: Proposing writer for MCP and Lua
kind: enhancement
priority: high
effort: m
status: backlog
---

## Description

- A proposing writer, wired at the composition root, implementing the consumer-side interfaces MCP (`mcp.EntityWriter`) and Lua (`lua.Mutator`) write through. It records ops in the open changeset instead of writing.
- One changeset per script run; for MCP one per session unless the client names one.
- Tool results say the write was proposed and return the changeset id and any validation warnings.
- MCP tools to show, submit and withdraw a changeset.
