---
id: RR-ZJI3BF8
type: review-response
title: Pipes outside tables spend the shared budget
finding: tableCells counted every pipe, so a code block with pipes made later tables escape.
severity: significant
resolution: Only chunks with a GFM delimiter row count; TestSanitizeMarkdown_PipesOutsideTablesAreFree.
status: addressed
---
