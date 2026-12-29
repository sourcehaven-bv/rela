---
id: RR-L8X615J
type: review-response
title: Exercise mail shutdown on startup failure
finding: The first test fixture did not configure the mail worker.
severity: minor
resolution: Configure the memory transport and verify that omitting teardown leaks outbox workers.
status: addressed
---
