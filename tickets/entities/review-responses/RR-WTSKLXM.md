---
id: RR-WTSKLXM
type: review-response
title: Config change lost during a long round
finding: The broker is lossy; a long round could let config-changed be dropped.
severity: significant
resolution: A separate goroutine reads broker events and cancels the loop with ErrWatchConfigChanged.
status: addressed
---
