---
id: RR-RX8PP1C
type: review-response
title: 'Code: _config 500 not problem+json'
finding: The decode failure answered with the plain JSON error shape.
severity: significant
resolution: Answer with WriteV1Error (problem+json) and log the cause; test checks the shape and that the cause does not leak.
status: addressed
---
