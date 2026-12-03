---
id: RR-E5A1LWH
type: review-response
title: 'Design: parsing under global h.mu'
finding: commitRound holds h.mu; parsing 1 MiB bodies there stalls the hub.
severity: significant
resolution: replayHash parses the body in the replay worker into an immutable *liveRows; commitRound stores the pointer.
status: addressed
---
