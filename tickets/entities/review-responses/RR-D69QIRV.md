---
id: RR-D69QIRV
type: review-response
title: validator duplicates validation's error shape
finding: validator.RuleError and CheckRules mirror validation's to satisfy arch-lint.
severity: minor
resolution: Godoc on validator.CheckRules says why it exists. The compact RuleError is the MCP shape without the Lua envelope, which MCP must not send.
status: addressed
---
