---
id: RR-ME7WWP0
type: review-response
title: pg evaluates the value three times
finding: The CASE WHEN count(v) > 0 wrapper is redundant.
severity: nit
resolution: 'Dropped the CASE: sum(v)::text || '','' || count(v)::text.'
status: addressed
---
