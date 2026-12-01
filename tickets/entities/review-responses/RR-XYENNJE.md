---
id: RR-XYENNJE
type: review-response
title: Event stream does not reconnect after a mid-stream drop
finding: events() let a body read error escape instead of reconnecting.
severity: critical
resolution: Read and network errors reconnect with backoff; 4xx other than 408/429 ends the stream. Regression test added.
status: addressed
---
