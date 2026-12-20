---
id: BUG-0AT37VX
type: bug
title: Incoming relation PATCH/DELETE judge meta on the path entity
description: Incoming relation PATCH and DELETE judge relation meta grants on the path entity (the edge target) instead of the edge source, so the response and ETag can expose meta hidden on the source.
why1: The incoming PATCH and DELETE handlers passed the path entity, which is the edge's target, to relationView and relationIfMatch.
why2: Both helpers were written for outgoing edges, where the path entity is the source that owns the meta grants.
why3: When incoming writes were added, only the read strips and the create learned to judge meta on the source; the write helpers kept a bare entity argument that does not say which endpoint it is.
why4: The helpers take an entity, not a relation endpoint, so passing the wrong row type-checks.
why5: No test ran an incoming write against meta grants that differ between the two endpoints.
prevention: relationMetaSource and edgeSourceRow pick the edge source row as GET does and pass it to relationView; TestV1IncomingRelationWrite_JudgesMetaOnSource pins the view and the ETag.
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Description

`handleV1UpdateRelation` and `handleV1DeleteRelation` with `direction=incoming`
pass the path entity (the edge target) to `relationIfMatch` and `relationView`.
Relation meta grants belong to the edge source (the peer), as
`visibleRelationMetaIncoming` does. Where the grants of the two rows differ, the
incoming PATCH response can serve meta hidden on the source, and its ETag hashes
that view. Found in the review of TKT-K03QEKK, which serves no ETag for an
incoming create for this reason.
