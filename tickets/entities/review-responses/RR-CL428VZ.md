---
id: RR-CL428VZ
type: review-response
title: Multi-type lowerer would emit an unresolvable union leaf
finding: lowerTraversal returned the unexpanded union leaf when the lowerer has several types; pageCond would then fail at request time.
severity: minor
resolution: With several row types an untyped union now declines with an UnsupportedConditionError asking for type=.
status: addressed
---
