---
id: RR-EWF1HRZ
type: review-response
title: Same-entity check on a live alias
finding: Inside a gate all rows are today's rows, so the check that an id still names the same entity must not be applied again.
severity: significant
resolution: The check runs only at the step from the instant to today. An instant case covers it.
status: addressed
---
