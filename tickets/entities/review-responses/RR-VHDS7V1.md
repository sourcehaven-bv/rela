---
id: RR-VHDS7V1
type: review-response
title: Locked rows were skipped silently
finding: A locked row was dropped with no output, so rela validate could report a clean run over rows it never read.
severity: significant
resolution: Locked rows are returned as Result.Unread and reported as not_checked errors on CLI text and JSON, MCP and HTTP analyze; a run with unread rows is not a pass.
status: addressed
---
