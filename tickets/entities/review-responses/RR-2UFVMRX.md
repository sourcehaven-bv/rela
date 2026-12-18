---
id: RR-2UFVMRX
type: review-response
title: Plan duplicates the per-hop gate builder
finding: visibility.Rollups.gate/alongGates/alongQuery already build the gated along query; a new visibility.Walk would be a second copy that can drift.
severity: significant
resolution: 'No new gate builder: visibility.Rollups.Reach reuses alongGates and alongQuery.'
status: addressed
---
