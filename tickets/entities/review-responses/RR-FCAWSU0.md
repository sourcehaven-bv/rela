---
id: RR-FCAWSU0
type: review-response
title: The check fails open without a delete version
finding: The delete version is written after the delete commits and a failure is only logged. Without it the old row stays open.
severity: significant
resolution: The check now uses the time since which the live row has held the id, not the history. Covered by FEAT-2 in the test.
status: addressed
---
