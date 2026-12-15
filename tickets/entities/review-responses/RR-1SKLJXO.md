---
id: RR-1SKLJXO
type: review-response
title: The file limit test did not cover the listed message
finding: It called only the store, not mintFileToken.
severity: minor
resolution: The test now goes through mintFileToken and checks the label and the empty token.
status: addressed
---
