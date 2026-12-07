---
id: RR-PM5N7LG
type: review-response
title: 'Go-path cap skipped with sort: or without type:'
finding: 'firstN only bounded queries with type: and no sort:, so those read every gated row before the 422.'
severity: significant
resolution: queryOptions.unordered drops the sort and reads the scope's types in windows for a count; TestSearchGroups_GoPathCapHoldsForSortAndNoType.
status: addressed
---
