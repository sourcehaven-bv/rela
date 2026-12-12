---
id: RR-T5I1OMX
type: review-response
title: 'Design: comment hook must read rules live'
finding: flows.yaml reloads; a hook bound to an engine at build keeps old rules.
severity: significant
resolution: The hook loads the current state per call.
status: addressed
---
