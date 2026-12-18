---
id: RR-EAXC5PA
type: review-response
title: CheckEdit is not a delta engine
finding: CheckEdit returns violations only, changedPaths is capped for audit, and list items pair by read origin, not by identity keys.
severity: significant
resolution: 'Addressed in the design: one walker in a leaf package internal/configtree emits every change with its class; CheckEdit becomes a filter; identity keys are the fallback for items without an origin.'
status: addressed
---
