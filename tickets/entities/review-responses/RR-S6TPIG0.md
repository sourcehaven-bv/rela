---
id: RR-S6TPIG0
type: review-response
title: Keep one representation of the output edge
finding: 'Plan held the edge twice: a bool on Output and a value passed to Create.'
severity: minor
resolution: Output.Relate is now flowcfg.Relate{Type, FromSubject}, passed as is to Outputs.Create.
status: addressed
---
