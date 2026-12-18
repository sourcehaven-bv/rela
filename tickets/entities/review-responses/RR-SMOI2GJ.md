---
id: RR-SMOI2GJ
type: review-response
title: Additions of locked keys were classed as declarative
finding: Design 12.4 said additions anywhere are declarative, which would make adding script or command keys pass without approval.
severity: critical
resolution: 'Addressed in the design: declarative means editable keys only; any added or changed locked key is a capability item.'
status: addressed
---
