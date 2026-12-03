---
id: RR-ZL1XQKS
type: review-response
title: Expiry timer uses nowFunc
finding: A stubbed clock would give a wrong timer duration.
severity: nit
resolution: The timer is replaced by context.WithDeadlineCause on real time.
status: addressed
---
