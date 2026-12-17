---
id: RR-RZKUQWE
type: review-response
title: Early refusals on a join still answered success
finding: An ambiguous to-do and a refused field patch answered 2xx before the join was tried, so a move's DELETE could still orphan the to-do.
severity: significant
resolution: Every refusal of a join answers refusedJoin (403) through one closure in updateFromTodo.
status: addressed
---
