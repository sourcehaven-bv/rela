---
id: RR-07X8TS1
type: review-response
title: Weak row grant tests
finding: The budget test never lets an update condition hold, and the compiler test covers read only.
severity: minor
resolution: One row of the page meets the update condition; the compiler cases run for read, update and delete.
status: addressed
---
