---
id: RR-FRLFUVX
type: review-response
title: 'Code: minor test robustness'
finding: go list stderr dropped; ReadDir error ignored; update leaves stale files; stdlib expansion churns on Go upgrades.
severity: minor
resolution: Stderr included; ReadDir error checked; update deletes stale files; stdlib types named but not expanded.
status: addressed
---
