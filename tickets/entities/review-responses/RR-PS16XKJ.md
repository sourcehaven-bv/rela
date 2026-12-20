---
id: RR-PS16XKJ
type: review-response
title: A position PATCH serves no ETag
finding: relation_position.go answers a move with 204 and no ETag although the move rewrote order meta, so a client's cached ETag is stale and its next conditional PATCH gets 412.
severity: minor
reason: Pre-existing and unrelated to which row judges meta; the client recovers with a GET. A move that answers the edge's new ETag changes the position contract and belongs in its own ticket on the move route.
status: deferred
---
