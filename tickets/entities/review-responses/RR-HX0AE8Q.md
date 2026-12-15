---
id: RR-HX0AE8Q
type: review-response
title: rela acl map omits relation writes of a conditional role
finding: writableRelations asks the gate without a source id, so every conditional role is refused.
severity: significant
resolution: acl.RelationWriteReach separates every row from some rows; the map and the expectations file show the latter as conditional.
status: addressed
---
