---
id: RR-ON2Z9CV
type: review-response
title: No-identity create verdicts include _content
finding: denyAllFields always used the update universe, so a create without identity carried a _content verdict.
severity: minor
resolution: denyAllFields takes the verb. A no-identity create case is in TestCheckContentWrite.
status: addressed
---
