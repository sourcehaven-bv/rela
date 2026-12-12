---
id: RR-4G494VO
type: review-response
title: Breadth wrapper must record per-probe id counts
finding: storetest.Breadth records the id count of each MatchingFaces call. A batch recorded as one call without ids would hide breadth regressions.
severity: minor
resolution: 'Plan: Breadth records one MatchingFacesBatch entry with the summed id count.'
status: addressed
---
