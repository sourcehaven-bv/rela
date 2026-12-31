---
id: RR-A01DTAZ
type: review-response
title: Depth tests hide the second failure
finding: The cases ran in a map loop without t.Run and the at-cap condition was always true.
severity: nit
resolution: Each case is a subtest, and the condition no longer has an always-true branch.
status: addressed
---
