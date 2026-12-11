---
id: RR-9ON458S
type: review-response
title: 'Merge test gaps: missing values, enum and multi-key sorts'
finding: No test covers a missing value across types, an enum sort, a multi-key sort or modified.
severity: minor
reason: The merge uses filter.QuerySortApply with the same specs as the single-type Go path, whose comparator tests cover these cases; TestMultiTypeList_MatchesReference covers the cross-type windowing.
status: deferred
---
