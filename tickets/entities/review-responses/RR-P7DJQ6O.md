---
id: RR-P7DJQ6O
type: review-response
title: MCP write results lose the type notice
finding: The always-failing rule reached MCP create/update results. With the notice only in the schema tool, an agent that skips schema never sees it. Show it on create_entity and update_entity results.
severity: significant
resolution: 'create_entity and update_entity results carry NOTICE: <text> after any WARNINGS section (typeNotice in internal/mcp/tools_entity.go); TestWriteResult_Notice.'
status: addressed
---
