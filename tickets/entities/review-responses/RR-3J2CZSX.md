---
id: RR-3J2CZSX
type: review-response
title: Monotonic test checks one direction only
finding: TestRelationUnion_Monotonic checked that adding a role never narrows, not that a set grants nothing no single role grants.
severity: significant
resolution: Added the upper-bound check over every subset.
status: addressed
---
