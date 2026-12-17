---
id: RR-TDGE712
type: review-response
title: World and blocked-world handling unspecified
finding: The gate needs the request world and a short-circuit when the world blocks all reads; an intermediate without a face in the world breaks the chain.
severity: minor
resolution: anchorWalk uses worldScopeFrom(ctx) and returns an empty set when the world blocks all reads; the gate is the request's readGateFromContext. A chain break on an entity without a face in the world is documented.
status: addressed
---
