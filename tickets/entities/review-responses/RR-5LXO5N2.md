---
id: RR-5LXO5N2
type: review-response
title: Loopback calls skip request stats
finding: Loopback calls do not appear in the access log.
severity: nit
reason: They are part of the outer request, which is logged; logging each internal call would double count.
status: wont-fix
---
