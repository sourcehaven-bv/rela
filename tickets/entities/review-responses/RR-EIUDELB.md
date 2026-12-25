---
id: RR-EIUDELB
type: review-response
title: 'Design: Skipping taken numbers one by one has no bound'
finding: After an import of 10,000 numbers above the counter, one create would run 10,000 lookups while every writer waits.
severity: significant
resolution: When the candidate is taken, the plan continues after the highest stored number, which costs one query.
status: addressed
---
