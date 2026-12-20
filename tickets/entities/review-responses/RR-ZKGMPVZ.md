---
id: RR-ZKGMPVZ
type: review-response
title: gatedListQuery.def is optional per caller
finding: Callers had to set def after gateListQuery, so a new route could forget it and diverge from the pushed path.
severity: significant
resolution: gateListQuery takes def as a parameter; gateAppListQuery and gantt pass it.
status: addressed
---
