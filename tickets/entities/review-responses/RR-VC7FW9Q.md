---
id: RR-VC7FW9Q
type: review-response
title: Per-proposer cap on the wrong grain
finding: All AI schedules sharing a run_as share one cap and can append to each other's changesets.
severity: significant
resolution: Cap and append match on identity plus source; godoc states source is a label, not an authentication boundary.
status: addressed
---
