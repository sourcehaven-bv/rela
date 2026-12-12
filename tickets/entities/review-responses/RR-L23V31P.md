---
id: RR-L23V31P
type: review-response
title: Expiry prune can deadlock
finding: Two writes holding row locks could each delete the other's expired row.
severity: significant
resolution: Prune before any row lock with DELETE ... FOR UPDATE SKIP LOCKED.
status: addressed
---
