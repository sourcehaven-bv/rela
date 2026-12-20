---
id: RR-3AUBGTE
type: review-response
title: List gate keeps the live rule on as-of reads
finding: gateListQuery and replaceHiddenSort judge as-of list reads by the live rule while search now uses the historical one.
severity: significant
resolution: 'Fixed in this PR: visibleForRead picks the historical rule on an as-of read for gateListQuery, replaceHiddenSort and gateSearchQuery; TestListGate_AsOfUsesHistoricalRule pins the list side.'
status: addressed
---
