---
id: RR-XU2ESH1
type: review-response
title: Empty object locked as not a list
finding: RowsOf accepts {} as an empty list (cleared Lua table); the client flagged it notList.
severity: significant
resolution: rowsShapeProblem treats an empty object as an empty list; test added.
status: addressed
---
