---
id: RR-DXSUTVX
type: review-response
title: Incoming create redacted meta against the path entity
finding: Meta and ETag of an incoming create were judged on the path entity, not the edge source (the peer).
severity: significant
resolution: Incoming meta is redacted with visibleRelationMetaIncoming; no ETag is served for an incoming create.
status: addressed
---
