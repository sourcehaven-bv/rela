---
id: RR-W9LA4KE
type: review-response
title: Entity delete cascades listed edges with hidden sources
finding: authorizeCascadeRelations resolves FromType from the raw store, so deleting an entity the client may delete also deletes listed edges whose source it cannot read.
severity: minor
resolution: Consistent with existing cascade semantics (BUG-1BXQDD); documented in GUIDE-acl-security and GUIDE-acl-overview.
status: addressed
---
