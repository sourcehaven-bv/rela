---
id: RR-L67AHK6
type: review-response
title: A failing rename hook on fs erases proposals after 24 h
finding: 'Outside the diff: on fs a failed rename hook leaves proposals on the old id, which the sweep erases after LongLook.'
severity: minor
reason: Design accepted for the fs tier (lost hooks are what the sweep repairs; TestProposalSweep_LostHook pins it); out of scope for this flake.
status: deferred
---
