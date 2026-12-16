---
id: RR-RII3VCY
type: review-response
title: Combining ops brings back a change the reviewer left out
finding: The combined patch took the base of the first op and the value of the last. A middle op that was rejected or edited came back without a conflict.
severity: critical
resolution: 'Design: the base of each op must equal the value of the selected op before it, or of the selected create. Otherwise the op is a conflict.'
status: addressed
---
