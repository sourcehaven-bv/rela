---
id: RR-U6DOGY1
type: review-response
title: The delete version was protected by a comment only
finding: It is a hash of hidden values too. A later handler could serialize it.
severity: minor
resolution: PlannedOp leaves it out of JSON. The stored op must keep it, so its comment says it never leaves the server, and TKT-45J3MAF must use its own response type.
status: addressed
---
