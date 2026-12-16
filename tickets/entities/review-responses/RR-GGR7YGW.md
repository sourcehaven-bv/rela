---
id: RR-GGR7YGW
type: review-response
title: Tenants share one retention.yaml
finding: There is no per-tenant config directory; the two-tenant test as planned cannot exist. Tenants that are not open never run maintenance.
severity: significant
resolution: One shared retention.yaml; the job runs per tenant schema. Each run schedules its next run 24h later via a new jobs.Job RunAfter; the existing tenant sweep opens evicted tenants with a due river_job so idle tenants are pruned too (user decision).
status: addressed
---
