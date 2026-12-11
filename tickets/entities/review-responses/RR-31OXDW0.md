---
id: RR-31OXDW0
type: review-response
title: Old readers fail on new uploads
finding: A binary before version 55 reads gen rows through the legacy key and fails.
severity: significant
resolution: Documented in the migration and the postgres guide as a rolling-upgrade rule. The failure is loud and transient and loses no data\; a two-release rollout was judged not worth it.
status: addressed
---
