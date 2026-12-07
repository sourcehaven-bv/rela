---
id: RR-WSWLT2C
type: review-response
title: Wakes do not cross nodes
finding: The hubs are in-process, so a write on another node never wakes this one.
severity: significant
resolution: Woken route subscriptions take part in the safety turns, bounding cross-node staleness to the safety period (about 14 s); documented.
status: addressed
---
