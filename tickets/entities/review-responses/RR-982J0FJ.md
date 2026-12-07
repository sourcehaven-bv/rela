---
id: RR-982J0FJ
type: review-response
title: Non-list value read as keyed empty rows
finding: keyedRows(nil) treated a non-list ours or base as no rows so the merge could push a deletion. Equal and Digest disagreed for two non-lists.
severity: significant
resolution: mergeRows falls back to whole value when a side is not a list. rowsForms gives a non-list its own form and Equal and Digest share it. Tests cover non-list and typed-slice sides.
status: addressed
---
