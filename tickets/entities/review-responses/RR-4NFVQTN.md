---
id: RR-4NFVQTN
type: review-response
title: Outer ORDER BY over UNION fails on both SQL backends
finding: orderKeySQL is an expression over bare properties; postgres and sqlite refuse it in a UNION ORDER BY.
severity: significant
resolution: 'Moot: the store union was dropped.'
status: addressed
---
