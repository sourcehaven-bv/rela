---
id: RR-F2B6O7F
type: review-response
title: Avg test gaps
finding: No partial Require, no int64 extremes, no exact tie, no MaxRollupPlaces+1, no integer with a roll-up scale.
severity: minor
resolution: Added runRollupAvgEdgeTests (Require, int64 extremes, ties, places bounds incl. places on sum) on all backends and two TestCompile_Avg rows. A multi-hop path avg is left to the shared path fold tests.
status: addressed
---
