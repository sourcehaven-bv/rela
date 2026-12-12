---
id: RR-VLW5L6W
type: review-response
title: Directory walk runs outside the pool
finding: Up to 4096 entries are walked before a slot is taken.
severity: minor
reason: The walk is bounded by operator config (4096 entries) and small next to a converter run\; taking the slot first would hold a slot during config errors.
status: wont-fix
---
