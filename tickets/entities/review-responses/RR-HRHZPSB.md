---
id: RR-HRHZPSB
type: review-response
title: Gate reads the base store, not the open transaction
finding: The Declarative's face matcher is the base store. Inside a delete Tx the batch, like PermitsReadFace today, reads committed rows only.
severity: minor
resolution: Unchanged behaviour. The godoc will not claim transaction consistency; no change in scope.
status: addressed
---
