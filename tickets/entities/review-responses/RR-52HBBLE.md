---
id: RR-52HBBLE
type: review-response
title: Condition pushdown value oracle missing from threat model
finding: lowerViewCondition refuses pushdown when a condition reads a field hidden on some row or the type differs; each part must keep both guards.
severity: significant
resolution: 'Added T7. Each type keeps its own lowerViewCondition guard because each runs the existing pipeline. Test: condition on a property hidden on some bug rows takes the Go path and admits none of them.'
status: addressed
---
