---
id: RR-4TBVT65
type: review-response
title: The same sort for every type is only a comment
finding: The per-type function returned all request values, so the last type's sort decided the merge.
severity: minor
resolution: The shared request values hold the sort. The per-type function only adds values to a copy.
status: addressed
---
