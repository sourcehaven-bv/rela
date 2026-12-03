---
id: RR-M8ONIRB
type: review-response
title: 'Drain in-flight requests before Close'
finding: 'A request inside the handler could hit a closed store.'
severity: significant
resolution: 'Design: Handler counts in-flight requests, answers 503 after Close starts, and Close waits (bounded) before closing services.'
status: addressed
---
