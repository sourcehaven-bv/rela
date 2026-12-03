---
id: RR-GXENW8K
type: review-response
title: view can only name the type's own view
finding: Validation allows one view per entity type; so view= names the view the request gets anyway.
severity: significant
reason: Parity with the SPA needs no second view per type; the SPA never names a view. Relaxing the rule touches validation and next-action and export lookups and is a product decision; reported to the coordinating session. Documented in the guide.
status: deferred
---
