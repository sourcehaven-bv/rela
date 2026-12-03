---
id: RR-UMCA1FN
type: review-response
title: Context error hides a committed write
finding: RoundTrip returned ctx.Err() even when the handler had finished.
severity: minor
resolution: The finished answer is returned; TestUILoopback_PanicAndCancel covers it.
status: addressed
---
