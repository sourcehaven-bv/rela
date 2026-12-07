---
id: RR-0GJII73
type: review-response
title: No cap on the number of summaries
finding: summary accepted any number of entries, duplicates included; each folds every row of every group, so one request could multiply the work.
severity: significant
resolution: At most maxGroupSummaries (8), duplicates refused with 400; both cases in TestListGroups_RefusesInvalidSummaries; documented.
status: addressed
---
