---
id: RR-86NSCRN
type: review-response
title: Refusals at the edges leave no audit row
finding: HTTP, MCP and Lua refuse before the entity manager, which is what records denied writes.
severity: significant
resolution: Each edge records one denied-write row with rule kind write-mode.
status: addressed
---
