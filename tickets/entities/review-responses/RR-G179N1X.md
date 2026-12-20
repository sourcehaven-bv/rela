---
id: RR-G179N1X
type: review-response
title: Differential tests do not prove pushdown
finding: Both sides could take the Go path and still agree.
severity: significant
resolution: The date range test checks CountMatched == 1 per request; it fails on all 7 cases when pushdown is disabled.
status: addressed
---
