---
id: RR-UJCA9KY
type: review-response
title: Non-cascade delete of a referenced target is stuck
finding: With direct writes refused an incoming row-derived edge cannot be unlinked by hand so DeleteEntity without cascade is blocked.
severity: significant
resolution: No refusal rule; users can unlink the edge. The cell stays and reads as a dangling id.
status: addressed
---
