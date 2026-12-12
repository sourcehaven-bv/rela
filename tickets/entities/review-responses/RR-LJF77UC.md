---
id: RR-LJF77UC
type: review-response
title: Raw backend error text in MCP not_checked errors
finding: '[security] CheckRuleFull''s err.Error() reached MCP callers, possibly including store error text.'
severity: minor
resolution: The error is logged; MCP returns a fixed message.
status: addressed
---
