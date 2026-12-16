---
id: RR-YZDKB5O
type: review-response
title: ValidateCreate runs for every batch entity
finding: judgeRows dry-runs every entity when the batch has any relation, also entities that are no endpoint.
severity: minor
reason: Pure CPU bounded by MaxBatchOperations; a per-endpoint index adds code for no measurable gain.
status: wont-fix
---
