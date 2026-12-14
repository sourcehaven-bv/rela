---
id: RR-ANUV6Q6
type: review-response
title: A case-only rename frees an id
finding: A rename that changes only the case retires nothing, so a delete under the new spelling leaves the old one free.
severity: significant
resolution: The time since which the live row has held the id covers it. Covered by FEAT-6 in the test.
status: addressed
---
