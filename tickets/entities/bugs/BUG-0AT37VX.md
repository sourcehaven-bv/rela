---
id: BUG-0AT37VX
type: bug
title: Incoming relation PATCH/DELETE judge meta on the path entity
description: Incoming relation PATCH and DELETE judge relation meta grants on the path entity (the edge target) instead of the edge source, so the response and ETag can expose meta hidden on the source.
status: backlog
---

## Description

`handleV1UpdateRelation` and `handleV1DeleteRelation` with `direction=incoming`
pass the path entity (the edge target) to `relationIfMatch` and `relationView`.
Relation meta grants belong to the edge source (the peer), as
`visibleRelationMetaIncoming` does. Where the grants of the two rows differ, the
incoming PATCH response can serve meta hidden on the source, and its ETag hashes
that view. Found in the review of TKT-K03QEKK, which serves no ETag for an
incoming create for this reason.
