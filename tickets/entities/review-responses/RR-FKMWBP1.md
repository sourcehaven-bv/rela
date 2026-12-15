---
id: RR-FKMWBP1
type: review-response
title: The 30 second wait can hide a lock that is released late
finding: If tenantResident.Close stopped closing the opened tenant, garbage collection could close the leaked connection within the 30 second wait, and the test would pass.
severity: minor
reason: The tests in internal/tenant erase once, without a retry, after a synchronous close of the opened tenant. A direct test of tenantResident.Close is separate from this race. 30 seconds is the time in which the erase command tells operators to expect the close.
status: wont-fix
---
