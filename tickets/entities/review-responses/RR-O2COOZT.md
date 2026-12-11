---
id: RR-O2COOZT
type: review-response
title: Roll-up properties in shared sort and filters
finding: queriedRollups blocks pushdown and a shared roll-up adds a per-type fold.
severity: minor
resolution: Roll-up properties may be shared columns (computed per row on read) but are refused in multi-type sort/filters/filter_controls at load in v1.
status: addressed
---
