---
id: RR-MV8M0NA
type: review-response
title: dry_run in the query would open other routes
finding: A check on ?dry_run=true alone would admit routes that ignore the parameter and write.
severity: critical
resolution: Only the entity-collection create is admitted, matched by route and method. A test sends dry_run=true to every route.
status: addressed
---
