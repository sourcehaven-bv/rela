---
id: RR-SF20CRI
type: review-response
title: Row structure errors are soft
finding: Soft InvalidType/InvalidValue lets over-max, nested and unknown-field rows save with a warning, so T1/T7 do not hold.
severity: critical
resolution: 'Plan: structural errors (not a list, row not a map, over max, nested cell, unknown field) use a new hard ValidationErrorRowsShape; cell errors stay soft. Test max+1 refused in default mode.'
status: addressed
---
