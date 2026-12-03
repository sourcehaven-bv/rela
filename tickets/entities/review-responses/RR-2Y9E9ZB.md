---
id: RR-2Y9E9ZB
type: review-response
title: 'Design: usage exit codes'
finding: 'Flag parse, extra args and access-log checks must keep their exit codes.'
severity: minor
resolution: '-h returns 0, parse and usage errors 2; TestMain_UsageErrors pins them.'
status: addressed
---
