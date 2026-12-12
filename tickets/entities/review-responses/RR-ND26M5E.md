---
id: RR-ND26M5E
type: review-response
title: Comment hook runs on the request ctx
finding: A client disconnect cancels the pushes.
severity: minor
resolution: The hook uses context.WithoutCancel.
status: addressed
---
