---
id: RR-NLPSP0W
type: review-response
title: min no longer counts an edge that surely matches beside a malformed element
finding: The type check ran before the match.
severity: minor
resolution: The match is tried first, and the type check only settles an open result. TestRelationConstraint_WhereOnTypedValues.
status: addressed
---
