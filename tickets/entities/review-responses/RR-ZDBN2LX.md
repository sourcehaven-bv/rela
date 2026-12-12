---
id: RR-ZDBN2LX
type: review-response
title: 'Design: relation rule names stored relation and source type'
finding: A relation_created rule matches the stored relation type and fires on the source. An inverse name or an on.entity that cannot be the source never fires and no load check catches it.
severity: critical
resolution: Load errors for an inverse name (naming the stored type) and for an on.entity type that cannot be the relation's source.
status: addressed
---
