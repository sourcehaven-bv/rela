---
id: RR-RSORXA3
type: review-response
title: Go errors on nil date ordered comparison
finding: evalOrdered treats nil < Date as ErrNilOperand under LoweringSemantics; store returns false.
severity: critical
resolution: Add Date to lowerableOrdered; update NilOrderedIsFalse docs; test nil date false and not() true.
status: addressed
---
