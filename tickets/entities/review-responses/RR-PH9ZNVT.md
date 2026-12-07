---
id: RR-PH9ZNVT
type: review-response
title: Kept analysis results unbounded in bytes
finding: maxSectionIssues bounds the issue count, not bytes; script errors carry stacks and captured output.
severity: significant
resolution: A result over 1 MiB as JSON is not kept; the cache holds at most 64 MiB; TestAnalyzeCache_DoesNotKeepAnOversizedResult.
status: addressed
---
