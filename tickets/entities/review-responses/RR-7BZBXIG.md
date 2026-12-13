---
id: RR-7BZBXIG
type: review-response
title: Nil graph lookup fails open in transitions
finding: With no lookup wired, not has_relation passed.
severity: significant
resolution: predicate.go returns errNoGraphLookup; TestHasRelationNilLookupRefuses.
status: addressed
---

**Finding:** With no lookup wired, not has_relation passed.
