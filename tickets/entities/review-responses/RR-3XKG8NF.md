---
id: RR-3XKG8NF
type: review-response
title: Dot-segment path parameters
finding: A param of .. could escape the intended route.
severity: significant
resolution: buildUrl rejects empty, . and .. values; test added.
status: addressed
---
