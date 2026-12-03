---
id: RR-PF1I8BH
type: review-response
title: Loopback does not recover handler panics
finding: A panic in a v1 handler called from a UI goroutine would end the process.
severity: significant
resolution: RoundTrip recovers and returns errLoopbackPanic (TestUILoopback_PanicAndCancel).
status: addressed
---
