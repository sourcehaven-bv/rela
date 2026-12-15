---
id: RR-HUMX1DO
type: review-response
title: Checks on stored rows run before the read gate
finding: The type check and the overlap with a delete would tell about rows and edges that the reviewer cannot read.
severity: significant
resolution: 'Design: steps 0 and 1 use op data only. Checks on stored rows follow the gates, and the overlap text names no other entity.'
status: addressed
---
