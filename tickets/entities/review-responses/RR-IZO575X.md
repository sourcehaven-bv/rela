---
id: RR-IZO575X
type: review-response
title: Two security seams untested
finding: The tenant refusal on the transaction handle and store reuse on a Configure save had no test.
severity: significant
resolution: Tests for tenant B refused tenant A's held ids, and for the same store and limiter after a Configure save and a reassembly.
status: addressed
---
