---
id: RR-3TLAM2P
type: review-response
title: gateHeaders mixes row-gate and face-set errors
finding: A rewrite could lose per-type isolation for face-set errors.
severity: minor
resolution: Batch row gate first, then the face-set lookup per type; both report through onGateErr once per type.
status: addressed
---
