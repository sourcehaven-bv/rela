---
id: RR-Z4KWCS7
type: review-response
title: Quoted tables bypass the cell count
finding: The delimiter-row regex missed tables inside block quotes or list items, so they counted zero cells (automated security review).
severity: significant
resolution: A chunk counts when any line holds both | and -; TestSanitizeMarkdown_QuotedTablesCount.
status: addressed
---
