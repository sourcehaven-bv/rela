---
id: RR-HJKHM5P
type: review-response
title: List value in a scalar property can match
finding: 'Emit row-condition predicates with Scalar: true so a list never matches.'
severity: nit
resolution: The compiler refuses a list property, and the bound predicates are scalar.
status: addressed
---
