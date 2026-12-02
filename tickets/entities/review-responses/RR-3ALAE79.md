---
id: RR-3ALAE79
type: review-response
title: Wide tables bypass the sanitiser cost bound
finding: 'CISO re-review on #108: a wide GFM header pads every short row, so 40 KB stored 16 MB in 3.1 s; the 0.2 s claim was wrong.'
severity: significant
resolution: Blocks over 4096 estimated table cells and blocks whose output exceeds twice their size are escaped. TestSanitizeMarkdown_WideTablesAreBounded pins time and output size; threat model corrected.
status: addressed
---
