---
id: RR-9N1P13W
type: review-response
title: 'Design: resolutions per op vs conflicts per row'
finding: Chained ops on one property had no rule for whose resolution counts.
severity: significant
resolution: A resolution belongs to the first op in the chain; keep-live refuses the later ops with reasonChainBroken.
status: addressed
---
