---
id: RR-IPDYOY0
type: review-response
title: The hang guard in the tests did not work for stdout
finding: The test checked the context only after runCommand returned, which never happens in the stdout case.
severity: minor
resolution: The test runs the command in a goroutine and fails after 30 seconds.
status: addressed
---
