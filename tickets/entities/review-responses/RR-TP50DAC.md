---
id: RR-TP50DAC
type: review-response
title: Proposed ids are known only to the write-target lookup
finding: update_entity, create_relation and the Lua relation bindings also read the target with Resolve and Family, so a later op on a proposed create would fail.
severity: critical
resolution: MCP gets a derived snapshot whose reader knows the session's creates. Lua gets a session-aware lookup in both helpers.
status: addressed
---
