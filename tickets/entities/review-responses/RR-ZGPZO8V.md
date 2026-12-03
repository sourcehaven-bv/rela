---
id: RR-ZGPZO8V
type: review-response
title: 'Design: body copied per sub'
finding: Each sub holding its own raw body multiplies memory by streams.
severity: significant
resolution: All subs of a pair share one immutable *liveRows; the drain drops the reference and keeps only keys and hashes. Bound stated in the design.
status: addressed
---
