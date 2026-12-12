---
id: RR-4X3GQZT
type: review-response
title: Use --ro-bind for per-run paths
finding: -try silently skips a path that vanished after the check.
severity: minor
resolution: Spec.ReadOnly emits --ro-bind; operator paths keep -try.
status: addressed
---
