---
id: RR-JUNHEJA
type: review-response
title: Copy guard log lines have no length limit
finding: A script or pattern error can quote a value of the source, at any length.
severity: minor
resolution: Each error is cut at 1000 characters.
status: addressed
---
