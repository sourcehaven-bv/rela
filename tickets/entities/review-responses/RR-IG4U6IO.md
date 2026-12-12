---
id: RR-IG4U6IO
type: review-response
title: Suite no longer exercises the per-type fallback on error
finding: erroringGate implements BatchRowGate, so the reader suite skipped the fallback error path.
severity: minor
resolution: FilterGateErrorDropsTypeFailClosedPerType runs the same case through a gate that hides the batch method.
status: addressed
---
