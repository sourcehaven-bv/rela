---
id: RR-SAUZWII
type: review-response
title: Watch does not check the edge mark's age
finding: Host.Watch checked only that the edge mark exists; a stored context could open a watch long after its request.
severity: significant
resolution: Watch now requires freshAPIEdge (age and credential expiry); TestWatch_Refusals has a stale-edge case.
status: addressed
---
