---
id: RR-M8V4G9H
type: review-response
title: MCP error entries should stay compact
finding: Embedding the full Lua envelope in every MCP error is large for an agent payload.
severity: minor
resolution: 'Plan: MCP carries rule, kind, entity_id and message; the CLI JSON keeps the full script envelope.'
status: addressed
---
