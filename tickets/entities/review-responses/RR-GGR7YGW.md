---
id: RR-GGR7YGW
type: review-response
title: Tenants share one retention.yaml
finding: There is no per-tenant config directory; the two-tenant test as planned cannot exist. Tenants that are not open never run maintenance.
severity: significant
resolution: Design states one shared file and a per-open-tenant run. Closed tenants remain a known limit pending the user's decision.
status: addressed
---
