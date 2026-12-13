---
id: RR-Q4IC4RT
type: review-response
title: Some manager writes do not set the store attribution
finding: DeleteRelation, the deletes, rename, restore and version tags skip withStoreAttribution, so a trigger's update after an unrelate has no author and no proposer.
severity: significant
resolution: All of them call it, and a test covers the unrelate with a trigger.
status: addressed
---
