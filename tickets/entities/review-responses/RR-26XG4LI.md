---
id: RR-26XG4LI
type: review-response
title: Full cache clears every entry
finding: At 64 entries the whole map was cleared, so more active readers thrash; result size unbounded.
severity: significant
resolution: The oldest entry is dropped; result size is bounded by maxSectionIssues per section; TestAnalyzeCache_FullCacheDropsTheOldest.
status: addressed
---
