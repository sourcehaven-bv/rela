---
id: RR-9ZGA0QY
type: review-response
title: Bulk relations PATCH skipped the renumber check
finding: upsertEdge and writeUpdateRelation can write _order_in but did not run the order-field check for other sources.
severity: significant
resolution: validateRelationOps runs the shared renumberOrderDenial for every edge update; TestRelationsBulk_IncomingOrderRenumberChecksEverySource.
status: addressed
---
