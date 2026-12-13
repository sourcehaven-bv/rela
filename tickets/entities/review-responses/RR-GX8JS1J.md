---
id: RR-GX8JS1J
type: review-response
title: A malformed value switches a guard rule off
finding: A stored value that is not of the declared type reads as empty, so amount>1000 does not apply to an amount of 5.000 and the copy goes ahead. Present since TKT-45B6U09.
severity: significant
resolution: validation.Service.CheckGuard reports the rule as not run when a clause or condition reads such a value. Only guards are this strict. TestCheckGuard_RuleNotDecided.
status: addressed
---
