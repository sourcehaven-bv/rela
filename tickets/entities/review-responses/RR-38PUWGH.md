---
id: RR-38PUWGH
type: review-response
title: Rows roll-up gates on the roll-up property only
finding: visibility/rollup.go shownOn checks col.Property, never the source rows property, so sum leaks a hidden source.
severity: critical
resolution: 'Plan: Column.Rows source; Values shows a value only when both source and roll-up property are shown; rows read in one batch per face. Test source hidden.'
status: addressed
---
