---
id: RR-SWHQ2BW
type: review-response
title: A script sees the old entity after a proposed update
finding: The binding reads the live row again, so the script may repeat its change.
severity: significant
resolution: The binding returns the readable row with the proposed values on top.
status: addressed
---
