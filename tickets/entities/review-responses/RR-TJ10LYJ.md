---
id: RR-TJ10LYJ
type: review-response
title: Tie-break type then id contradicts the order contract
finding: Ids are unique across types and the comparator breaks ties on id only. With no sort the Go path returns rows grouped by type.
severity: significant
resolution: Ties break on id ascending only. With no sort the merged order is id ascending on every path.
status: addressed
---
